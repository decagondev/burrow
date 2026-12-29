#!/usr/bin/env bash
# wireguard-smoke.sh - Burrow in a WireGuard tunnel (W56-S05): starts the
# peer (build/wgpeer, tests/wg/peer), which writes Burrow's files, puts them
# with tests/wg/session.sh on a FAT disk (/mnt), boots, runs the session and
# checks what crossed the card (tests/wg/clear.py). The peer is reached at
# the host's own address, which is behind Burrow's gateway, so that a full
# tunnel needs its route to the endpoint; without one, at 10.0.2.2.
# Needs no root on the host. Docs: docs/06-guides/NETWORKING.md.
#
# Usage: tests/smoke/wireguard-smoke.sh <build-dir> <img> <root.img> [timeout]
set -euo pipefail
B="$1" IMG="$2" ROOT="$3" TIMEOUT="${4:-400}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W/wg"
. tests/smoke/ports.sh
P=$(free_port)
HOST_IP=$(python3 - <<'PY'
import socket
s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
try:
    s.connect(("192.0.2.1", 9))  # sends nothing: which address would be used
    ip = s.getsockname()[0]
except OSError:
    ip = "127.0.0.1"
print("10.0.2.2" if ip.startswith(("127.", "10.0.2.", "10.77.0.")) else ip)
PY
)
cp tests/wg/session.sh "$W/wg/session.sh"
"$B/wgpeer" "$P" "$HOST_IP" "$W/wg" > "$W/wg-peer.log" 2>&1 &
PEER=$!
trap 'kill $PEER 2>/dev/null || true' EXIT
for _ in $(seq 50); do grep -q listening "$W/wg-peer.log" && break; sleep 0.1; done
grep -q listening "$W/wg-peer.log" || { cat "$W/wg-peer.log"; echo "WIREGUARD FAIL: the peer did not start"; exit 1; }
OUT_IMG=$(realpath "$W")/wg.img CONF=$(realpath "$W")/wg
(cd kernel && ${GO:-go} run ./cmd/mkfat -o "$OUT_IMG" -label wgtest -size 40 "$CONF")
cp "$ROOT" "$W/wg-root.img"
drive() { echo "-drive file=$1,format=raw,if=ide,index=$2,media=disk"; }
QEMU_EXTRA="$(drive "$W/wg-root.img" 1) $(drive "$B/net-data.img" 2) $(drive "$W/wg.img" 3) -nic user,id=wgnic,model=${NIC_MODEL:-e1000} -object filter-dump,id=wgdump,netdev=wgnic,file=$W/wg.pcap,maxlen=256" \
  tests/smoke/smoke.sh "$IMG" tests/smoke/expect/wireguard.txt "$TIMEOUT" tests/smoke/keys/wireguard.keys
python3 tests/wg/clear.py "$W/wg.pcap" "$P"
