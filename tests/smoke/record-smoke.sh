#!/usr/bin/env bash
# record-smoke.sh - make record-smoke (W60-S04): /bin/rec on go.img hears a
# steady 523 Hz from the host through an AC'97, then through QEMU's HD Audio
# codec with a microphone (hda-micro), at the card's rate and at 16000 Hz
# mono, and while Burrow plays 440 Hz; the host's recording of what Burrow
# played must have 440 Hz and nothing of the microphone. Skips without
# PulseAudio. Docs: docs/04-plan/waves/WAVE-60-chat-and-calls.md (S04).
set -euo pipefail
IMG=$1 OUT=$2
. tests/smoke/pulse.sh
pulse_ok || { echo "RECORD SMOKE SKIP (no pulseaudio and pulseaudio-utils, or a QEMU without pa)"; exit 0; }
trap pulse_stop EXIT
one() {   # NAME DEVICES
  mkdir -p "$OUT/$1"
  pulse_start "$OUT/$1"
  SMOKE_NAME=record-$1 QEMU_EXTRA="$QEMU_SOUND $2" \
    tests/smoke/smoke.sh "$IMG" tests/smoke/expect/record.txt 120 tests/smoke/keys/record.keys
  pulse_stop
  heard "$(dirname "$OUT")/smoke-record-$1.log"
  python3 tests/smoke/checkwav.py "$OUT/$1/room.wav" chord 1 440
}
# heard LOG: each of rec's three recordings had the 523 Hz (a recording
# begins with a few hundredths of a second of silence, hence the 4 %)
heard() {
  tr -d '\r' < "$1" | awk '/^rec: .* peak/ { n++; for (i = 1; i < NF; i++) { if ($i == "peak") p = $(i + 1) + 0; if ($i == "about") hz = $(i + 1) + 0 }
    print "record: " $0; if (p < 1000 || hz < 502 || hz > 544) bad = 1 } END { exit bad || n != 3 }' ||
    { echo "RECORD SMOKE FAIL: want 523 Hz three times"; return 1; }
}
one ac97 "-device AC97,audiodev=snd0"
one hda "-device intel-hda -device hda-micro,audiodev=snd0"
trap - EXIT
echo "RECORD SMOKE PASS (AC'97 and HD Audio)"
