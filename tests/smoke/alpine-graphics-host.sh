# alpine-graphics-host.sh - the host's side of alpine.sh's graphics part, the
# M61 demo (W61-S11), sourced by tests/smoke/alpine.sh. make
# graphics-demo-smoke: a virtio card that draws with this machine's OpenGL
# and an Intel HD Audio card that QEMU records. make real-demo-smoke: this
# PC's own graphics chip and sound card, lent by scripts/realhw.sh, whose
# speakers its own microphone hears. After the boot part_check wants the
# page's picture right and by the card, the note without a gap while Doom
# and Firefox drew, and on the real chip more pictures than by the CPU.
# Docs: docs/04-plan/waves/WAVE-61-bare-metal.md (S11), REAL_HARDWARE_BENCH.md.
. tests/smoke/alpine-web-host.sh
QEMU_MORE="${QEMU_MORE:-} -drive file=build/emu-data.img,format=raw,if=virtio,snapshot=on"
REAL_DEMO=
if [ -n "${REALHW_GPU:-}" ] && [ -n "${REALHW_SOUND:-}" ]; then
  REAL_DEMO=1
  : > "$D/headless"
  HOMEFILES="$HOMEFILES headless"
  EXPECT=tests/smoke/expect/alpine-real-graphics.txt KEYS=tests/smoke/keys/alpine-real-graphics.keys
  QEMU_MORE="$QEMU_MORE -device vfio-pci,host=$REALHW_GPU,rombar=0"
  SOUND_CARD="-device vfio-pci,host=$REALHW_SOUND"
else
  SOUND_CARD="-device intel-hda -device hda-output,audiodev=snd0"
  QEMU_MORE="$QEMU_MORE -vga none -device virtio-vga-gl,xres=1024,yres=768"
  SMOKE_VNC=$(mktemp -u "${TMPDIR:-/tmp}/burrow-vnc.XXXXXX")
  export SMOKE_VNC QEMU_DISPLAY=egl-headless GBM_ALWAYS_SOFTWARE=1
fi
graphics_cleanup() { [ -z "${SMOKE_VNC:-}" ] || rm -f "${SMOKE_VNC:?}"; }
CLEANUP=graphics_cleanup

# faster WHAT CARD CPU TIMES: the card made that many times the CPU's pictures
faster() {
  echo "graphics-demo: $1: ${2:-none} a second by the card, ${3:-none} by the CPU"
  python3 -c 'import sys; c, p, t = map(float, sys.argv[1:]); sys.exit(c < p * t)' "${2:-0}" "${3:-1}" "$4" ||
    { echo "GRAPHICS DEMO FAIL: $1: the card is not $4 times as fast"; return 1; }
}
real_check() {
  local log="$W/smoke-alpine-real-graphics.log" f
  web_checks cpu-picture cpu-rate || return 1
  faster Doom "$(doom_fps "$log" card)" "$(doom_fps "$log" cpu)" 1.5 || return 1
  faster WebGL "$(page_rate card)" "$(page_rate cpu)" 2 || return 1
  for f in quiet alone doom page; do
    PATH="$PATH:/usr/sbin:/sbin" debugfs -R "dump /home/burrow/$f.wav $W/graphics-$f.wav" "$ROOT" > /dev/null 2>&1
  done
  python3 tests/smoke/real-sound.py on "$W/graphics-quiet.wav" 1000 "$W/graphics-alone.wav" "$W/graphics-doom.wav" "$W/graphics-page.wav"
}
doom_fps() { grep -ao "alpine: doom $2 [0-9.]*" "$1" | head -1 | cut -d' ' -f4; }
page_rate() { grep "^check $1-rate ok" "$CHATLOG" | cut -d' ' -f4; }
part_check() {
  local c n=() draws=virgl
  [ -z "$REAL_DEMO" ] || draws=Intel
  for c in picture rate shown scroll video again; do n+=("card-$c"); done
  web_checks "${n[@]}" || return 1
  grep '^check c' "$CHATLOG" | sed 's/^check /graphics-demo: /'
  grep -q "^check card-picture ok .*$draws" "$CHATLOG" || { echo "GRAPHICS DEMO FAIL: the card did not draw"; return 1; }
  if [ -n "$REAL_DEMO" ]; then
    real_check || return 1
  else
    python3 tests/smoke/checkwav.py "$WAV" steady 440 20 || { echo "GRAPHICS DEMO FAIL: the note had a gap"; return 1; }
  fi
  echo "GRAPHICS DEMO PASS"
}
