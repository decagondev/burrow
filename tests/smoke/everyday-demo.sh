#!/usr/bin/env bash
# everyday-demo.sh - the M56 demo (W56-S09, make everyday-demo-smoke): a
# letter typed on a German keyboard, with an emoji, is saved to an exFAT
# stick and printed on a network printer while the desktop is watched over
# RDP through a WireGuard tunnel. Boots <img> (go-svc.img) on <root> with
# the network, X, GTK and EMUDATA disks and the stick; tests/everyday holds
# what burrow runs, tests/smoke/everyday-host.py is the printer and the
# watcher, build/wgpeer the tunnel's far end. After the boot the stick is
# read on the host. Needs ssh, Xvfb and xdotool; no root on the host.
#
# Usage: tests/smoke/everyday-demo.sh <build-dir> <img> <root.img> [timeout]
# Docs: docs/04-plan/waves/WAVE-56-everyday-pieces.md (S09).
set -euo pipefail
B="$1" IMG="$2" ROOT="$3" TIMEOUT="${4:-600}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W/everyday"
. tests/smoke/ports.sh
WORK="${NET_CACHE:-$HOME/.cache/burrow-net}/everyday-demo"
[ -n "${SMOKE_OUT:-}" ] && WORK="${NET_CACHE:-$HOME/.cache/burrow-net}/par/$(echo "$SMOKE_OUT" | tr / _)/everyday-demo"
S=$(free_port) WG=$(free_port) RDP=$(free_port) PP=$(free_port) PI=$(free_port)
E="$W/everyday" STICK="$W/everyday-stick.img"
"$B/wgpeer" "$WG" 10.0.2.2 "$E" "$RDP" > "$W/everyday-peer.log" 2>&1 &
PEER=$!
python3 tests/smoke/everyday-host.py "$B" "$S" "$RDP" "$PP" "$PI" "$WORK" > "$W/everyday-host.log" 2>&1 &
HOST=$!
trap 'kill $PEER $HOST 2>/dev/null || true' EXIT
sleep 2
kill -0 $PEER 2>/dev/null || { cat "$W/everyday-peer.log"; echo "EVERYDAY DEMO FAIL: the tunnel's far end did not start"; exit 1; }
kill -0 $HOST 2>/dev/null || { cat "$W/everyday-host.log"; echo "EVERYDAY DEMO FAIL: the host side did not start"; exit 1; }
sed "s/@PORT@/$PP/; s/@PASSWORD@/door-key-9/" tests/everyday/root.sh > "$E/root.sh"
printf '%s\n' "write tests/everyday/ready.sh home/burrow/ready.sh" "write $E/root.sh home/burrow/root.sh" \
  "write tests/everyday/done.sh home/burrow/done.sh" "write tests/everyday/xinitrc home/burrow/.xinitrc" \
  "write tests/keys/vconsole.conf etc/vconsole.conf" "mkdir etc/wireguard" "write $E/split.conf etc/wireguard/home.conf" |
  PATH="$PATH:/usr/sbin:/sbin" debugfs -w "$ROOT" > /dev/null 2>&1
"$B/mkexfat" -size 64 -label STICK format "$STICK"
drive() { echo "-drive file=$1,format=raw,if=virtio,snapshot=on"; }
status=0
QEMU_EXTRA="-drive file=$ROOT,format=raw,if=ide,index=1,media=disk $(drive "$B/net-data.img") $(drive "$B/x11-data.img") $(drive "$B/gtk-data.img") $(drive "$B/emu-data.img") \
  -device qemu-xhci,id=xhci -drive file=$STICK,format=raw,if=none,id=stick -device usb-storage,bus=xhci.0,port=1,drive=stick \
  -nic user,model=${NIC_MODEL:-virtio-net-pci},hostfwd=tcp:127.0.0.1:$S-:22" \
  tests/smoke/smoke.sh "$IMG" tests/smoke/expect/everyday-demo.txt "$TIMEOUT" tests/smoke/keys/everyday-demo.keys || status=$?
[ $status = 0 ] && { wait $HOST || status=$?; }
cat "$W/everyday-host.log"
[ $status = 0 ] || { cat "$W/everyday-peer.log"; exit $status; }
grep -q "the desktop at 10.77.0.2:3389 through the tunnel" "$W/everyday-peer.log" || { echo "EVERYDAY DEMO FAIL: the desktop did not come through the tunnel"; exit 1; }
letter=$("$B/mkexfat" cat "$STICK" brief.txt)
[ "$letter" = "Grüße aus Zürich 😀" ] || { echo "EVERYDAY DEMO FAIL: the stick's letter reads: $letter"; exit 1; }
echo "EVERYDAY DEMO PASS (\"$letter\" typed, saved on the stick, printed, and watched through the tunnel)"
