#!/usr/bin/env bash
# Phase 4: record mon0 continuously and delete the oldest captures above 150 GB.
set -euo pipefail
((EUID == 0)) || { echo "Run with sudo: sudo $0" >&2; exit 1; }
repo=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)

mkdir -p /var/lib/wirelens/captures
chmod 700 /var/lib/wirelens/captures

install -m 755 "$repo/scripts/wirelens-prune" /usr/local/sbin/
install -m 644 "$repo/systemd/wirelens-capture.service" /etc/systemd/system/
install -m 644 "$repo/systemd/wirelens-prune.service" /etc/systemd/system/
install -m 644 "$repo/systemd/wirelens-prune.timer" /etc/systemd/system/
systemctl daemon-reload
systemctl enable wirelens-capture.service wirelens-prune.timer
systemctl restart wirelens-capture.service wirelens-prune.timer
echo "Done. WireLens is recording to /var/lib/wirelens/captures"
