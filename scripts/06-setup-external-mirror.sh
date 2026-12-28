#!/usr/bin/env bash
# Phase 3 (optional): send a second copy of the traffic out through enp4s0.
# Connect only a computer to that port, never a switch or router.
# Safe to run more than once. It does not interrupt mon0 or the recording.
set -euo pipefail
((EUID == 0)) || { echo "Run with sudo: sudo $0" >&2; exit 1; }
repo=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)

port=enp4s0
sysctl_file=/etc/sysctl.d/99-wirelens.conf
sysctl_line="net.ipv6.conf.$port.disable_ipv6 = 1"

ip link show dev "$port" >/dev/null || { echo "Interface not found: $port" >&2; exit 1; }
if [[ -n $(ip -4 -o addr show dev "$port" scope global) ]]; then
    echo "$port has an IP address, so it is already in use. Aborting." >&2
    exit 1
fi

# Keep WireLens from sending its own IPv6 traffic to the analyzer.
grep -qxF "$sysctl_line" "$sysctl_file" 2>/dev/null || echo "$sysctl_line" >> "$sysctl_file"
sysctl -p "$sysctl_file"

existing=$(ovs-vsctl --bare --columns=name find Mirror name=mirror-external)
if [[ -n $existing ]]; then
    echo "mirror-external already exists, skipping."
else
    # One transaction: the port never works as a normal bridge port.
    ovs-vsctl \
        -- --may-exist add-port br-tap "$port" \
        -- --id=@p2 get Port enp2s0 \
        -- --id=@p3 get Port enp3s0 \
        -- --id=@out get Port "$port" \
        -- --id=@m create Mirror name=mirror-external \
           select-src-port=@p2,@p3 output-port=@out \
        -- add Bridge br-tap mirrors @m
fi
ip link set "$port" up

# Bring the port up after every reboot.
mkdir -p /etc/systemd/system/wirelens-net.service.d
install -m 644 "$repo/systemd/wirelens-net.service.d/external-mirror.conf" /etc/systemd/system/wirelens-net.service.d/
systemctl daemon-reload
echo "Done. Connect the analyzer to $port and capture there with Wireshark."
