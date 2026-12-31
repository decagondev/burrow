#!/usr/bin/env bash
# webcam-smoke.sh - make webcam-smoke (W60-S07): /dev/video0 on go.img with
# webcams written for usb-redir (tests/smoke/usbredir/webcam.py): one by a
# Logitech C920's own descriptors, over an isochronous endpoint, and one
# over a bulk endpoint. Every picture /bin/cam gets must be, byte for byte,
# one of the two the camera sends (their CRC-32 is compared), at 25 to 31
# a second. Skips without QEMU's usb-redir.
# Docs: docs/04-plan/waves/WAVE-60-chat-and-calls.md (S07).
set -euo pipefail
IMG=$1 OUT=$2
Q=${QEMU:-qemu-system-x86_64}
"$Q" -device help 2>&1 | grep -q 'name "usb-redir"' || { echo "WEBCAM SMOKE SKIP (no usb-redir in this QEMU)"; exit 0; }
SOCK=$(mktemp -d /tmp/burrow-webcam.XXXXXX)
trap 'kill $(jobs -p) 2> /dev/null || true; rm -rf "${SOCK:?}"' EXIT
mkdir -p "$OUT"
LOGS=$(dirname "$OUT")

for camera in c920 bulk; do
  python3 tests/smoke/usbredir/webcam.py "$camera" "$SOCK/$camera" > "$OUT/$camera.log" 2>&1 &
  peer=$!
  for _ in $(seq 50); do [ -S "$SOCK/$camera" ] && break; sleep 0.1; done
  SMOKE_NAME=webcam-$camera QEMU_EXTRA="-device qemu-xhci,id=xhci -chardev socket,id=peer,path=$SOCK/$camera -device usb-redir,chardev=peer,id=eye,bus=xhci.0,port=1" \
    tests/smoke/smoke.sh "$IMG" "tests/smoke/expect/webcam-$camera.txt" 120 "tests/smoke/keys/webcam-$camera.keys" ||
    { cat "$OUT/$camera.log"; exit 1; }
  wait "$peer" || { cat "$OUT/$camera.log"; echo "WEBCAM SMOKE FAIL: the $camera camera"; exit 1; }
  cat "$OUT/$camera.log"
  tr -d '\r' < "$LOGS/smoke-webcam-$camera.log" | python3 tests/smoke/usbredir/checkcam.py "$OUT/$camera.log"
done
echo "WEBCAM SMOKE PASS"
