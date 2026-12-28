#!/usr/bin/env bash
# Install the terminal dashboard as the "wirelens" command.
set -euo pipefail
((EUID == 0)) || { echo "Run with sudo: sudo $0" >&2; exit 1; }
repo=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)

if ! command -v python3 >/dev/null 2>&1; then
    apt-get update
    apt-get install -y python3
fi
install -m 755 "$repo/scripts/wirelens" /usr/local/bin/
echo "Done. Run: wirelens"
