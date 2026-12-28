#!/usr/bin/env bash
# Phase 1: update Debian, install the required packages and enable the services.
set -euo pipefail
((EUID == 0)) || { echo "Run with sudo: sudo $0" >&2; exit 1; }

apt-get update
apt-get full-upgrade -y
apt-get install -y \
    openvswitch-switch \
    wireshark-common \
    tshark \
    tcpdump \
    ethtool \
    iproute2 \
    pciutils \
    smartmontools \
    chrony \
    htop

systemctl enable --now openvswitch-switch
systemctl enable --now chrony
echo "Done. Next: sudo ./scripts/02-setup-bridge.sh"
