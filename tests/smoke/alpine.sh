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
# hear the pair three times. With ALPINE_PART=firefox (S06, the second
# boot) the session is tests/smoke/alpine-firefox-session.sh with its keys
# and expect files, the host also serves browser-pages.py's pages and a
# script page over HTTP and HTTPS (a certificate for 10.0.2.2; its CA in
# the home), and after the boot Firefox's headless PNG, copied off the
# root, must match tests/smoke/expect/alpine-firefox-headless.screen.
# With ALPINE_PART=demo (S07, make alpine-demo-smoke: the M52 demo) the
# session is tests/smoke/alpine-demo-session.sh with keys/alpine-demo.keys
# and expect/alpine-demo.txt, the host serves the HTTP pages, the
# .xinitrc puts ~/.local/bin first in dwm's PATH (dmenu finds a launcher
# burrow-apk exported there), and after the boot mpg123's tone must be
# heard once and e2fsck must accept the root. QEMU_MORE adds drives (the
# demo's DEVDATA, for btop). W53's parts (ALPINE_PART=docs, ...: make
# alpine-programs-smoke) each have a session, keys and expect file named
# after the part, and tests/smoke/alpine-<part>-host.sh, sourced here, adds
# the part's files to the home and defines part_check, run after the boot
# before e2fsck. It may set QEMU_SOUND, the audiodev snd0 (W60-S05: one
# that records), SOUND_CARD, the card on it (W61-S11), and CLEANUP, run at
# the end.
# Never reaches the internet.
# Usage: tests/smoke/alpine.sh <img> <root.img> <x11-data.img> <pod-data.img> [timeout]
# Docs: docs/04-plan/waves/WAVE-52-alpine-containers.md (S04..S07).
set -euo pipefail
IMG="$1" ROOT="$2" X11="$3" DATA="$4" TIMEOUT="${5:-2400}"
W="${SMOKE_OUT:-build}"; mkdir -p "$W"
. tests/smoke/ports.sh
R=$(free_port)
M=$(free_port)
D=$(mktemp -d)
PART=${ALPINE_PART:-}
SESSION=${ALPINE_SESSION:-tests/smoke/alpine-session.sh}
EXPECT=${ALPINE_EXPECT:-tests/smoke/expect/alpine.txt}
KEYS=${ALPINE_KEYS:-tests/smoke/keys/alpine.keys}
HOMEFILES="session.sh .xinitrc red.png note.txt tone.wav"
SERVERS=
CLEANUP=   # a part's own (W60-S05)
trap 'rm -rf "$D"; kill $REG $MIR $SERVERS 2>/dev/null || true; $CLEANUP' EXIT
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
cp "$SESSION" "$D/session.sh"
XINITRC='sh ~/session.sh > /dev/tty1 2>&1 &\nexec dwm\n'
if [ "$PART" = demo ]; then
  SESSION=${ALPINE_SESSION:-tests/smoke/alpine-demo-session.sh} EXPECT=tests/smoke/expect/alpine-demo.txt
  HOMEFILES="session.sh .xinitrc red.png tone.wav"
  XINITRC='export PATH=$HOME/.local/bin:$PATH\nsh ~/session.sh > /dev/tty1 2>&1 &\nexec dwm\n'
  python3 tests/smoke/browser-pages.py "$D/www"
  HP=$(free_port)
  python3 -m http.server "$HP" --bind 127.0.0.1 --directory "$D/www" > "$W/alpine-www.log" 2>&1 &
  SERVERS=$!
  sed "s/@PORT@/$HP/g" "$SESSION" > "$D/session.sh"
  KEYS=${ALPINE_KEYS:-tests/smoke/keys/alpine-demo.keys}
fi
if [ "$PART" = firefox ]; then
  SESSION=${ALPINE_SESSION:-tests/smoke/alpine-firefox-session.sh} EXPECT=tests/smoke/expect/alpine-firefox.txt
  HOMEFILES="session.sh .xinitrc ca.pem"
  # the pages (NetSurf's, W24) and one whose script turns it from red to blue
  python3 tests/smoke/browser-pages.py "$D/www"
  printf '<html><head><title>script page</title></head><body style="margin:0;background:#c02020"><div style="width:200px;height:200px;background:#20c040"></div><script>document.body.style.background="#2040c0"</script></body></html>\n' > "$D/www/script.html"
  # a CA Firefox is told to trust, and the server's own certificate signed by it (Firefox refuses
  # a CA certificate used as the server's: MOZILLA_PKIX_ERROR_CA_CERT_USED_AS_END_ENTITY)
  openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj "/CN=Burrow test CA" \
    -keyout "$D/ca.key" -out "$D/ca.pem" 2> /dev/null
  openssl req -newkey rsa:2048 -nodes -subj /CN=10.0.2.2 -keyout "$D/tls.key" -out "$D/tls.csr" 2> /dev/null
  printf 'subjectAltName=IP:10.0.2.2\nbasicConstraints=critical,CA:FALSE\nextendedKeyUsage=serverAuth\n' > "$D/tls.ext"
  openssl x509 -req -in "$D/tls.csr" -CA "$D/ca.pem" -CAkey "$D/ca.key" -CAcreateserial -days 1 \
    -extfile "$D/tls.ext" -out "$D/tls.pem" 2> /dev/null
  HP=$(free_port) TP=$(free_port)
  python3 -m http.server "$HP" --bind 127.0.0.1 --directory "$D/www" > "$W/alpine-www.log" 2>&1 &
  SERVERS=$!
  python3 tests/smoke/tls-server.py "$TP" "$D/www" "$D/tls.pem" "$D/tls.key" > "$W/alpine-tls.log" 2>&1 &
  SERVERS="$SERVERS $!"
  sed "s/@PORT@/$HP/g; s/@TLSPORT@/$TP/g" "$SESSION" > "$D/session.sh"
  sed "s/@PORT@/$HP/g; s/@TLSPORT@/$TP/g" "${ALPINE_KEYS:-tests/smoke/keys/alpine-firefox.keys}" > "$W/alpine-firefox.keys"
  KEYS="$W/alpine-firefox.keys"
fi
HOOK=tests/smoke/alpine-$PART-host.sh
if [ -n "$PART" ] && [ -f "$HOOK" ]; then # W53: a group's own part
  SESSION=${ALPINE_SESSION:-tests/smoke/alpine-$PART-session.sh} EXPECT=tests/smoke/expect/alpine-$PART.txt
  KEYS=${ALPINE_KEYS:-tests/smoke/keys/alpine-$PART.keys}
  HOMEFILES="session.sh .xinitrc"
  cp "$SESSION" "$D/session.sh"
  . "$HOOK"
fi
printf "$XINITRC" > "$D/.xinitrc"
{
  printf 'rm /etc/burrow-apk.conf\nrm /etc/pod-registry\nwrite %s /etc/burrow-apk.conf\nsif /etc/burrow-apk.conf mode 0100644\nwrite %s /etc/pod-registry\n' "$D/burrow-apk.conf" "$D/registry"
  for f in $HOMEFILES; do
    mode=0100644; [ $f = session.sh ] && mode=0100755
    printf 'rm /home/burrow/%s\nwrite %s /home/burrow/%s\nsif /home/burrow/%s uid 1000\nsif /home/burrow/%s gid 1000\nsif /home/burrow/%s mode %s\n' $f "$D/$f" $f $f $f $f $mode
  done
} | PATH="$PATH:/usr/sbin:/sbin" debugfs -w "$ROOT" >/dev/null 2>&1
python3 tests/smoke/oci-registry.py "$R" --images "$HOME/.cache/burrow-pod/images" > "$W/oci-registry.log" 2>&1 &
REG=$!
python3 tests/smoke/apk-mirror.py "$M" > "$W/apk-mirror.log" 2>&1 &
MIR=$!
WAV="$W/alpine.wav"
QEMU_EXTRA="-drive file=$ROOT,format=raw,if=virtio -drive file=$X11,format=raw,if=virtio -drive file=$DATA,format=raw,if=virtio,snapshot=on -nic user,model=${NIC_MODEL:-e1000} ${QEMU_SOUND:--audiodev wav,id=snd0,path=$WAV} ${SOUND_CARD:--device AC97,audiodev=snd0} ${QEMU_MORE:-}" \
  tests/smoke/smoke.sh "$IMG" "${ALPINE_EXPECT:-$EXPECT}" "$TIMEOUT" "$KEYS"
if [ -n "$PART" ] && [ -f "$HOOK" ]; then
  part_check || exit 1
  PATH="$PATH:/usr/sbin:/sbin" e2fsck -fn "$ROOT" >/dev/null || { echo "ALPINE DISK FAIL: e2fsck rejects $ROOT"; exit 1; }
  echo "ALPINE DISK PASS (e2fsck after the $PART part)"
  exit 0
fi
if [ "$PART" = firefox ]; then
  echo "alpine: the host served $(grep -c 'GET ' "$W/alpine-www.log") requests over HTTP"
  PATH="$PATH:/usr/sbin:/sbin" debugfs -R "dump /home/burrow/ff.png $W/alpine-ff.png" "$ROOT" > /dev/null 2>&1
  python3 tests/smoke/png2ppm.py "$W/alpine-ff.png" "$W/screen-alpine-ff-headless.ppm" &&
    python3 tests/smoke/checkscreen.py tests/smoke/expect/alpine-firefox-headless.screen ||
    { echo "ALPINE FIREFOX FAIL: the headless screenshot is not the script page"; exit 1; }
  echo "ALPINE FIREFOX PASS (headless screenshot: the script ran)"
  PATH="$PATH:/usr/sbin:/sbin" e2fsck -fn "$ROOT" >/dev/null || { echo "ALPINE DISK FAIL: e2fsck rejects $ROOT"; exit 1; }
  echo "ALPINE DISK PASS (e2fsck after Firefox)"
  exit 0
fi
if [ "$PART" = demo ]; then
  python3 tests/smoke/checkwav.py "$WAV" tones 1 || { echo "ALPINE DEMO FAIL: mpg123's tone not heard"; exit 1; }
  echo "ALPINE DEMO SOUND PASS (mpg123 heard)"
  PATH="$PATH:/usr/sbin:/sbin" e2fsck -fn "$ROOT" >/dev/null || { echo "ALPINE DISK FAIL: e2fsck rejects $ROOT"; exit 1; }
  echo "ALPINE DISK PASS (e2fsck after the demo)"
  exit 0
fi
python3 tests/smoke/checkwav.py "$WAV" tones 3 || { echo "ALPINE SOUND FAIL: mpg123, aplay and play's tones not all heard"; exit 1; }
echo "ALPINE SOUND PASS (mpg123, aplay and play heard)"
note=$(PATH="$PATH:/usr/sbin:/sbin" debugfs -R 'cat /home/burrow/note.txt' "$ROOT" 2>/dev/null)
case $note in
*"changed in alpine"*) echo "ALPINE NOTE PASS (mousepad's change on the root)" ;;
*) echo "ALPINE NOTE FAIL: note.txt is: $note"; exit 1 ;;
esac
PATH="$PATH:/usr/sbin:/sbin" e2fsck -fn "$ROOT" >/dev/null || { echo "ALPINE DISK FAIL: e2fsck rejects $ROOT"; exit 1; }
echo "ALPINE DISK PASS (e2fsck after the session)"
