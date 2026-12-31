#!/usr/bin/env bash
# loose-ends-demo.sh - M59 (W59-S05, make loose-ends-demo-smoke): boots
# <img> (go-unix-dhcp.img: login, and DHCP asked for) twice on <root> with
# the NETDATA disk. On the first boot root writes a fixed address into
# /etc/net.conf; on the second a host port is forwarded to that address, and
# tests/smoke/loose-ends-host.py logs in there and cuts its connection.
#
# Usage: tests/smoke/loose-ends-demo.sh <build-dir> <img> <root.img> [timeout]
set -euo pipefail
B="$1" IMG="$2" ROOT="$3" TIMEOUT="${4:-300}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"
. tests/smoke/ports.sh
WORK="${NET_CACHE:-$HOME/.cache/burrow-net}/loose-ends"
[ -n "${SMOKE_OUT:-}" ] && WORK="${NET_CACHE:-$HOME/.cache/burrow-net}/par/$(echo "$SMOKE_OUT" | tr / _)/loose-ends"
DISKS="-drive file=$ROOT,format=raw,if=ide,index=1,media=disk -drive file=$B/net-data.img,format=raw,if=ide,index=2,media=disk"
QEMU_EXTRA="$DISKS" tests/smoke/smoke.sh "$IMG" tests/smoke/expect/netconf-1.txt 120 tests/smoke/keys/netconf-1.keys
P=$(free_port)
python3 tests/smoke/loose-ends-host.py "$P" "$WORK" > "$W/loose-ends-host.log" 2>&1 &
HOST=$!
trap 'kill $HOST 2>/dev/null || true' EXIT
QEMU_EXTRA="$DISKS -nic user,model=${NIC_MODEL:-e1000},hostfwd=tcp:127.0.0.1:$P-10.0.2.77:22" \
  tests/smoke/smoke.sh "$IMG" tests/smoke/expect/loose-ends-demo.txt "$TIMEOUT" tests/smoke/keys/loose-ends-demo.keys
status=0
wait $HOST || status=$?
cat "$W/loose-ends-host.log"
exit $status
