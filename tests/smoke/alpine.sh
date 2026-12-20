#!/usr/bin/env bash
# alpine.sh - Alpine's GTK and Qt programs in dwm (W52-S04, make
# alpine-smoke): <root.img> (a fresh root with the set-user-id X server)
# gets /etc/burrow-apk.conf naming the host's registry and Alpine mirror,
# and in burrow's home the session script (tests/smoke/alpine-session.sh),
# an .xinitrc starting it beside dwm, a solid red PNG and a note; <img>
# (go-unix.img) boots on it with the X disk and PODDATA.
# tests/smoke/keys/alpine.keys logs burrow in and types startx (a short
# line: a long one wraps, and its echo is hard to check). After the boot
# the note copied out of the root must hold mousepad's change, and e2fsck
# must accept the root. The image the plan calls go-alpine.img is
# go-unix.img with these disks and an AC'97 that QEMU records (S05): the
# home also gets tone.wav (user/tone.c's 440 Hz, then 880 Hz), which the
# session plays through mpg123, aplay and sox's play, and checkwav.py must
# hear the pair three times. Never reaches the internet.
# Usage: tests/smoke/alpine.sh <img> <root.img> <x11-data.img> <pod-data.img> [timeout]
# Docs: docs/04-plan/waves/WAVE-52-alpine-containers.md (S04, S05).
set -euo pipefail
IMG="$1" ROOT="$2" X11="$3" DATA="$4" TIMEOUT="${5:-2400}"
W="${SMOKE_OUT:-build}"; mkdir -p "$W"
. tests/smoke/ports.sh
R=$(free_port)
M=$(free_port)
D=$(mktemp -d)
trap 'rm -rf "$D"; kill $REG $MIR 2>/dev/null || true' EXIT
DIGEST=$(grep "'alpine325'" scripts/pod-images.py | grep -o 'sha256:[0-9a-f]*') || {
  echo "ALPINE SMOKE FAIL: no alpine325 in scripts/pod-images.py"; exit 1; }
printf 'IMAGE=host:%s/alpine325@%s\nREPOS="http://10.0.2.2:%s/v3.25/main http://10.0.2.2:%s/v3.25/community"\nPULL_FLAGS=--tls-verify=false\n' \
  "$R" "$DIGEST" "$M" "$M" > "$D/burrow-apk.conf"
echo "host:$R" > "$D/registry"
python3 - "$D/red.png" <<'EOF'
import struct, sys, zlib
w, h = 800, 600
row = b'\0' + b'\xff\x00\x00' * w
def chunk(t, d):
    return struct.pack('>I', len(d)) + t + d + struct.pack('>I', zlib.crc32(t + d))
png = b'\x89PNG\r\n\x1a\n' + chunk(b'IHDR', struct.pack('>IIBBBBB', w, h, 8, 2, 0, 0, 0))
png += chunk(b'IDAT', zlib.compress(row * h)) + chunk(b'IEND', b'')
open(sys.argv[1], 'wb').write(png)
EOF
python3 - "$D/tone.wav" <<'EOF'
import math, struct, sys
rate, frames = 44100, b''
for hz, s in ((440, 1.0), (880, 0.5)):  # user/tone.c's pair, checkwav.py's tones
    for i in range(int(rate * s)):
        v = int(12000 * math.sin(2 * math.pi * hz * i / rate))
        frames += struct.pack('<hh', v, v)
fmt = struct.pack('<IHHIIHH', 16, 1, 2, rate, rate * 4, 4, 16)
open(sys.argv[1], 'wb').write(b'RIFF' + struct.pack('<I', 36 + len(frames)) + b'WAVEfmt ' + fmt + b'data' + struct.pack('<I', len(frames)) + frames)
EOF
printf 'a note from Burrow\n' > "$D/note.txt"
cp "${ALPINE_SESSION:-tests/smoke/alpine-session.sh}" "$D/session.sh"
printf 'sh ~/session.sh > /dev/tty1 2>&1 &\nexec dwm\n' > "$D/.xinitrc"
{
  printf 'rm /etc/burrow-apk.conf\nrm /etc/pod-registry\nwrite %s /etc/burrow-apk.conf\nsif /etc/burrow-apk.conf mode 0100644\nwrite %s /etc/pod-registry\n' "$D/burrow-apk.conf" "$D/registry"
  for f in session.sh .xinitrc red.png note.txt tone.wav; do
    mode=0100644; [ $f = session.sh ] && mode=0100755
    printf 'rm /home/burrow/%s\nwrite %s /home/burrow/%s\nsif /home/burrow/%s uid 1000\nsif /home/burrow/%s gid 1000\nsif /home/burrow/%s mode %s\n' $f "$D/$f" $f $f $f $f $mode
  done
} | PATH="$PATH:/usr/sbin:/sbin" debugfs -w "$ROOT" >/dev/null 2>&1
python3 tests/smoke/oci-registry.py "$R" --images "$HOME/.cache/burrow-pod/images" > "$W/oci-registry.log" 2>&1 &
REG=$!
python3 tests/smoke/apk-mirror.py "$M" > "$W/apk-mirror.log" 2>&1 &
MIR=$!
WAV="$W/alpine.wav"
QEMU_EXTRA="-drive file=$ROOT,format=raw,if=virtio -drive file=$X11,format=raw,if=virtio -drive file=$DATA,format=raw,if=virtio,snapshot=on -nic user,model=${NIC_MODEL:-e1000} -audiodev wav,id=snd0,path=$WAV -device AC97,audiodev=snd0 ${QEMU_MORE:-}" \
  tests/smoke/smoke.sh "$IMG" "${ALPINE_EXPECT:-tests/smoke/expect/alpine.txt}" "$TIMEOUT" "${ALPINE_KEYS:-tests/smoke/keys/alpine.keys}"
python3 tests/smoke/checkwav.py "$WAV" tones 3 || { echo "ALPINE SOUND FAIL: mpg123, aplay and play's tones not all heard"; exit 1; }
echo "ALPINE SOUND PASS (mpg123, aplay and play heard)"
note=$(PATH="$PATH:/usr/sbin:/sbin" debugfs -R 'cat /home/burrow/note.txt' "$ROOT" 2>/dev/null)
case $note in
*"changed in alpine"*) echo "ALPINE NOTE PASS (mousepad's change on the root)" ;;
*) echo "ALPINE NOTE FAIL: note.txt is: $note"; exit 1 ;;
esac
PATH="$PATH:/usr/sbin:/sbin" e2fsck -fn "$ROOT" >/dev/null || { echo "ALPINE DISK FAIL: e2fsck rejects $ROOT"; exit 1; }
echo "ALPINE DISK PASS (e2fsck after the session)"
