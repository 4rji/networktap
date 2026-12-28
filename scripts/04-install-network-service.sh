#!/usr/bin/env bash
# Phase 3: bring the interfaces up automatically after every reboot.
set -euo pipefail
((EUID == 0)) || { echo "Run with sudo: sudo $0" >&2; exit 1; }
repo=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)

install -m 644 "$repo/systemd/wirelens-net.service" /etc/systemd/system/
systemctl daemon-reload
systemctl enable wirelens-net.service
systemctl restart wirelens-net.service
echo "Done. Next: sudo ./scripts/05-install-capture.sh"
