#!/usr/bin/env bash
# real-sound.sh - make real-sound-smoke (W61-S02): go.img plays on the PC's
# own speakers and its own microphone hears it. Needs the sound card lent:
#   scripts/realhw.sh sound <in the build's container> make real-sound-smoke
# (REALHW names it); skips without. Plays at half volume for six seconds.
# Never run beside other smokes. Docs: docs/05-testing/REAL_HARDWARE_BENCH.md.
set -euo pipefail
IMG=$1 OUT=$2
[ -n "${REALHW:-}" ] || { echo "REAL SOUND SMOKE SKIP (no card lent: scripts/realhw.sh sound ...)"; exit 0; }
mkdir -p "$OUT"
rm -f "$OUT"/*.wav "$OUT/heard.img"
truncate -s 64M "$OUT/heard.img"
mkfs.fat -F 32 -n HEARD "$OUT/heard.img" > /dev/null
QEMU_EXTRA="-drive file=$OUT/heard.img,format=raw,if=ide,index=1,media=disk -device vfio-pci,host=$REALHW" \
  tests/smoke/smoke.sh "$IMG" tests/smoke/expect/real-sound.txt 90 tests/smoke/keys/real-sound.keys
for f in low high mute; do mcopy -o -i "$OUT/heard.img" "::/$f.wav" "$OUT/$f.wav"; done
python3 tests/smoke/real-sound.py "$OUT/low.wav" "$OUT/high.wav" "$OUT/mute.wav"
