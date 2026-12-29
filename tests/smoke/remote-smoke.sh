#!/usr/bin/env bash
# remote-smoke.sh - Burrow's desktop reached from the host (W56-S06, make
# remote-smoke): boots <img> (go-svc.img: kargs svc login) on <root> with
# the NETDATA, X and EMUDATA disks and host ports to ssh and RDP;
# tests/smoke/remote-host.py does everything over ssh, RDP and VNC while
# the console waits to run startx for burrow. The ssh work directory is on
# Linux's file system (ssh-smoke.sh). Needs Xvfb, xdotool and ssh.
#
# Usage: tests/smoke/remote-smoke.sh <build-dir> <img> <root.img> [timeout]
set -euo pipefail
B="$1" IMG="$2" ROOT="$3" TIMEOUT="${4:-600}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"
. tests/smoke/ports.sh
WORK="${NET_CACHE:-$HOME/.cache/burrow-net}/remote-smoke"
[ -n "${SMOKE_OUT:-}" ] && WORK="${NET_CACHE:-$HOME/.cache/burrow-net}/par/$(echo "$SMOKE_OUT" | tr / _)/remote-smoke"
S=$(free_port) R=$(free_port) V=$(free_port)
python3 tests/smoke/remote-host.py "$B" "$S" "$R" "$V" "$WORK" > "$W/remote-host.log" 2>&1 &
HOST=$!
trap 'kill $HOST 2>/dev/null || true' EXIT
drive() { echo "-drive file=$1,format=raw,if=virtio,snapshot=on"; }
status=0
QEMU_EXTRA="-drive file=$ROOT,format=raw,if=ide,index=1,media=disk $(drive "$B/net-data.img") $(drive "$B/x11-data.img") $(drive "$B/emu-data.img") -nic user,model=${NIC_MODEL:-virtio-net-pci},hostfwd=tcp:127.0.0.1:$S-:22,hostfwd=tcp:127.0.0.1:$R-:3389" \
  tests/smoke/smoke.sh "$IMG" tests/smoke/expect/remote.txt "$TIMEOUT" tests/smoke/keys/remote.keys || status=$?
[ $status = 0 ] && { wait $HOST || status=$?; }
cat "$W/remote-host.log"
exit $status
