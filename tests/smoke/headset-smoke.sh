#!/usr/bin/env bash
# headset-smoke.sh - make headset-smoke (W60-S06): USB sound on go.img beside
# an AC'97. QEMU's usb-audio is pulled out in the middle of a tone, which
# goes on from the AC'97, and plugged in again; then two devices written for
# usb-redir with real ones' descriptors (tests/smoke/usbredir/headset.py):
# a class 1.0 headset that plays and records at once, and class 2.0 speakers
# at high speed that run by their own clock. checkwav.py measures what each
# card played. Skips what QEMU has no device for.
# Docs: docs/04-plan/waves/WAVE-60-chat-and-calls.md (S06).
set -euo pipefail
IMG=$1 OUT=$2
Q=${QEMU:-qemu-system-x86_64}
has() { "$Q" -device help 2>&1 | grep -q "name \"$1\""; }
SOCK=$(mktemp -d /tmp/burrow-headset.XXXXXX)
trap 'kill $(jobs -p) 2> /dev/null || true; rm -rf "${SOCK:?}"' EXIT
mkdir -p "$OUT"
CARDS="-audiodev wav,id=snd0,path=$OUT/@/ac97.wav -device AC97,audiodev=snd0 -device qemu-xhci,id=xhci"

boot() {   # NAME DEVICES
  SMOKE_NAME=headset-$1 QEMU_EXTRA="${CARDS//@/$1} $2" \
    tests/smoke/smoke.sh "$IMG" "tests/smoke/expect/headset-$1.txt" 120 "tests/smoke/keys/headset-$1.keys"
}
check() { python3 tests/smoke/checkwav.py "$@"; }

if has usb-audio; then
  mkdir -p "$OUT/pull"
  boot pull "-audiodev wav,id=snd1,path=$OUT/pull/usb.wav -audiodev wav,id=snd2,path=$OUT/pull/again.wav -device usb-audio,id=usbsnd,audiodev=snd1,bus=xhci.0,port=1"
  check "$OUT/pull/usb.wav" chord 1 440     # until it was pulled out
  check "$OUT/pull/again.wav" chord 0.8 660 # and plugged in again (a file each: a new voice starts its file afresh)
  check "$OUT/pull/ac97.wav" chord 1 440    # the rest of the tone
else
  echo "headset-smoke: no usb-audio in this QEMU: that part skipped"
fi

redir() {   # NAME DEVICE: boots with a device of headset.py
  mkdir -p "$OUT/$1"
  python3 tests/smoke/usbredir/headset.py "$2" "$SOCK/$1" "$OUT/$1/usb.wav" > "$OUT/$1/headset.log" 2>&1 &
  local peer=$!
  for _ in $(seq 50); do [ -S "$SOCK/$1" ] && break; sleep 0.1; done
  boot "$1" "-chardev socket,id=peer,path=$SOCK/$1 -device usb-redir,chardev=peer,bus=xhci.0,port=1"
  wait "$peer" || { cat "$OUT/$1/headset.log"; echo "HEADSET SMOKE FAIL: the $2"; exit 1; }
  cat "$OUT/$1/headset.log"
}

if has usb-redir; then
  redir headset razer
  check "$OUT/headset/usb.wav" chord 0.9 440
  grep -aq "headset: 48000 Hz.* 2:1:0=00 2:2:1=00ec 2:2:2=00ec 3:1:0=00 3:2:0=0000" "$OUT/headset/headset.log" ||
    { echo "HEADSET SMOKE FAIL: the switches"; exit 1; }
  tr -d '\r' < "$(dirname "$OUT")/smoke-headset-headset.log" | awk '/^rec: .* peak/ { n++
    for (i = 1; i < NF; i++) { if ($i == "peak") p = $(i + 1) + 0; if ($i == "about") hz = $(i + 1) + 0 }
    print "headset: " $0; if (p < 8000 || hz < 502 || hz > 544) bad = 1 } END { exit bad || n != 2 }' ||
    { echo "HEADSET SMOKE FAIL: want 523 Hz twice"; exit 1; }
  redir clock khadas
  check "$OUT/clock/usb.wav" chord 2.5 440
  awk '/^headset:/ { rate = $2; for (i = 1; i < NF; i++) if ($(i + 1) == "frames") f = $i }
    END { if (rate != 48000 || f < 48.05 || f > 48.15) { print "HEADSET SMOKE FAIL: " f " frames a ms, want 48.10"; exit 1 } }' \
    "$OUT/clock/headset.log"
else
  echo "headset-smoke: no usb-redir in this QEMU: that part skipped"
fi
echo "HEADSET SMOKE PASS"
