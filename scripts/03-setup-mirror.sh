#!/usr/bin/env bash
# Phase 3: create mon0 and mirror the bridge traffic to it.
# Safe to run more than once: an existing mirror is not duplicated.
set -euo pipefail
((EUID == 0)) || { echo "Run with sudo: sudo $0" >&2; exit 1; }

sysctl_file=/etc/sysctl.d/99-wirelens.conf
sysctl_line='net.ipv6.conf.mon0.disable_ipv6 = 1'

ovs-vsctl --may-exist add-port br-tap mon0 -- set Interface mon0 type=internal
ip link set mon0 up

grep -qxF "$sysctl_line" "$sysctl_file" 2>/dev/null || echo "$sysctl_line" >> "$sysctl_file"
sysctl -p "$sysctl_file"

existing=$(ovs-vsctl --bare --columns=name find Mirror name=mirror-local)
if [[ -n $existing ]]; then
    echo "mirror-local already exists, skipping."
else
    # Only incoming traffic is selected, so forwarded packets are not duplicated.
    ovs-vsctl \
        -- --id=@p2 get Port enp2s0 \
        -- --id=@p3 get Port enp3s0 \
        -- --id=@mon get Port mon0 \
        -- --id=@m create Mirror name=mirror-local \
           select-src-port=@p2,@p3 output-port=@mon \
        -- add Bridge br-tap mirrors @m
fi
echo "Done. Next: sudo ./scripts/04-install-network-service.sh"
