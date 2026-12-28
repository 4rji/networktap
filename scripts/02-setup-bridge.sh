#!/usr/bin/env bash
# Phase 2: create the transparent bridge between the endpoint and the router.
# Safe to run more than once.
set -euo pipefail
((EUID == 0)) || { echo "Run with sudo: sudo $0" >&2; exit 1; }

bridge=br-tap
ports=(enp2s0 enp3s0)

# Refuse to use a port that has an IP: it is probably the management port.
for port in "${ports[@]}"; do
    ip link show dev "$port" >/dev/null || { echo "Interface not found: $port" >&2; exit 1; }
    if [[ -n $(ip -4 -o addr show dev "$port" scope global) ]]; then
        echo "$port has an IP address. Bridging it could cut your SSH session. Aborting." >&2
        exit 1
    fi
done

ovs-vsctl --may-exist add-br "$bridge"
for port in "${ports[@]}"; do
    ovs-vsctl --may-exist add-port "$bridge" "$port"
    ip link set "$port" up
done
ip link set "$bridge" up

ovs-vsctl show
echo "Done. Next: sudo ./scripts/03-setup-mirror.sh"
