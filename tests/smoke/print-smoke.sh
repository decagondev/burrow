#!/usr/bin/env bash
# print-smoke.sh - printing from Burrow (W56-S07, make print-smoke): boots
# <img> (go-svc.img) on <root> with the NETDATA and EMUDATA disks and a host
# port to ssh; tests/smoke/print-host.py runs the printers and does
# everything over ssh while the console waits for its report. The printers
# are the host's, on its loopback.
#
# Usage: tests/smoke/print-smoke.sh <build-dir> <img> <root.img> [timeout]
set -euo pipefail
B="$1" IMG="$2" ROOT="$3" TIMEOUT="${4:-600}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"
. tests/smoke/ports.sh
WORK="${NET_CACHE:-$HOME/.cache/burrow-net}/print-smoke"
[ -n "${SMOKE_OUT:-}" ] && WORK="${NET_CACHE:-$HOME/.cache/burrow-net}/par/$(echo "$SMOKE_OUT" | tr / _)/print-smoke"
S=$(free_port) PRINTERS="$(free_port) $(free_port) $(free_port) $(free_port)"
python3 tests/smoke/print-host.py "$B" "$S" $PRINTERS "$WORK" > "$W/print-host.log" 2>&1 &
HOST=$!
sleep 2; kill -0 $HOST 2>/dev/null || { cat "$W/print-host.log"; echo "PRINT SMOKE FAIL: the host side did not start"; exit 1; }
trap 'kill $HOST 2>/dev/null || true' EXIT
drive() { echo "-drive file=$1,format=raw,if=virtio,snapshot=on"; }
status=0
QEMU_EXTRA="-drive file=$ROOT,format=raw,if=ide,index=1,media=disk $(drive "$B/net-data.img") $(drive "$B/emu-data.img") -nic user,model=${NIC_MODEL:-virtio-net-pci},hostfwd=tcp:127.0.0.1:$S-:22" \
  tests/smoke/smoke.sh "$IMG" tests/smoke/expect/print.txt "$TIMEOUT" tests/smoke/keys/print.keys || status=$?
[ $status = 0 ] && { wait $HOST || status=$?; }
cat "$W/print-host.log"
exit $status
