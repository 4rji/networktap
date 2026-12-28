#!/usr/bin/env bash
# Start a disposable WireLens server in Docker, installed with the scripts of
# this repository. Log in as tap, password tap-login.
#   ./lab/up.sh [port]                       default: 2222
#   docker rm -f wirelens-lab-2222           delete it
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
repo=$(cd "$here/../.." && pwd)
port=${1:-2222}
name=wirelens-lab-$port

docker build -q -t wirelens-lab "$here" >/dev/null
docker rm -f "$name" >/dev/null 2>&1 || true
docker run -d --name "$name" --hostname wirelens \
    --cap-add NET_ADMIN --cap-add SYS_ADMIN --cap-add NET_RAW --cap-add SYS_NICE --cap-add IPC_LOCK \
    --security-opt apparmor=unconfined --security-opt seccomp=unconfined \
    --device /dev/net/tun --cgroupns private --tmpfs /run --tmpfs /run/lock \
    -v "$repo:/repo:ro" -p "127.0.0.1:$port:22" wirelens-lab >/dev/null

for _ in $(seq 60); do
    docker exec "$name" ovs-vsctl --timeout=1 show >/dev/null 2>&1 && break
    sleep 0.5
done
docker exec "$name" bash /repo/app/lab/net.sh
for script in 02-setup-bridge 03-setup-mirror 04-install-network-service 05-install-capture 07-install-dashboard; do
    docker exec "$name" "/repo/scripts/$script.sh" >/dev/null
done
echo "Ready: ssh -p $port tap@127.0.0.1"
