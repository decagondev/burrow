# alpine-gl-host.sh - the host's side of alpine.sh's gl part (W61-S10, make
# browser-gl-smoke), sourced by tests/smoke/alpine.sh: the server with
# gl.html, Mesa's disk, without which X does not use a card, and a virtio card that draws with this machine's OpenGL, whose
# screen only QEMU's VNC server can read (gl-smoke.sh). After the boot
# part_check wants every check of the page good, twice, and the card's name
# where the card drew. Docs: docs/04-plan/waves/WAVE-61-bare-metal.md (S10).
. tests/smoke/alpine-web-host.sh
DRAWS=virgl
if [ -n "${REALHW:-}" ]; then # the PC's own chip, lent by scripts/realhw.sh
  DRAWS=Intel
  : > "$D/headless"
  HOMEFILES="$HOMEFILES headless"
  EXPECT=tests/smoke/expect/alpine-real-gl.txt KEYS=tests/smoke/keys/alpine-real-gl.keys
  QEMU_MORE="${QEMU_MORE:-} -device vfio-pci,host=$REALHW,rombar=0"
else
  QEMU_MORE="${QEMU_MORE:-} -drive file=build/emu-data.img,format=raw,if=virtio,snapshot=on -vga none -device virtio-vga-gl,xres=1024,yres=768"
fi
[ -n "${REALHW:-}" ] || SMOKE_VNC=$(mktemp -u "${TMPDIR:-/tmp}/burrow-vnc.XXXXXX")
[ -n "${REALHW:-}" ] || export SMOKE_VNC QEMU_DISPLAY=egl-headless GBM_ALWAYS_SOFTWARE=1
gl_cleanup() { [ -z "${SMOKE_VNC:-}" ] || rm -f "${SMOKE_VNC:?}"; }
CLEANUP=gl_cleanup
part_check() {
  local c n=()
  for c in picture rate shown scroll video again; do n+=("card-$c" "cpu-$c"); done
  web_checks "${n[@]}" || return 1
  grep '^check c' "$CHATLOG" | sed 's/^check /browser-gl: /'
  grep -q '^check card-picture ok .*'"$DRAWS" "$CHATLOG" || { echo "BROWSER GL FAIL: the card did not draw"; return 1; }
  grep -q '^check cpu-picture ok .*llvmpipe' "$CHATLOG" || { echo "BROWSER GL FAIL: the CPU did not draw"; return 1; }
  echo "BROWSER GL PASS"
}
