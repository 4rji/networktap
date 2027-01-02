#!/usr/bin/env bash
# Build the Mac app.
#   ./build.sh             leaves it in build/bin/WireLens Network TAP.app
#   ./build.sh install     also copies it to /Applications
# It works on Apple silicon and Intel. The icon is build/appicon.png.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
app="build/bin/WireLens Network TAP.app"
wails=github.com/wailsapp/wails/v2/cmd/wails@v2.17.6  # Same version as go.mod

case ${1:-} in
    '' | install) ;;
    *) echo "Usage: $0 [install]" >&2; exit 1 ;;
esac
[[ $(uname) == Darwin ]] || { echo "Run this on a Mac. To build on Linux, see README.md." >&2; exit 1; }
xcode-select -p >/dev/null 2>&1 || { echo "The Xcode command line tools are missing. Run: xcode-select --install" >&2; exit 1; }
command -v go >/dev/null || { echo "Go is missing. Install it from https://go.dev/dl/ or run: brew install go" >&2; exit 1; }

go run "$wails" build -clean -platform darwin/universal
[[ -d "$app" ]] || { echo "The build did not create $app" >&2; exit 1; }

if [[ ${1:-} == install ]]; then
    rm -rf "/Applications/WireLens Network TAP.app"
    cp -R "$app" /Applications/
    touch "/Applications/WireLens Network TAP.app"  # So Finder shows a new icon
    echo "Done. Open it with: open -a 'WireLens Network TAP'"
else
    echo "Done. Open it with: open '$PWD/$app'"
fi
