# alpine-video-host.sh - the host's side of alpine.sh's video part (W60-S08,
# make video-call-smoke), sourced by tests/smoke/alpine.sh: the C920 of
# software (tests/smoke/usbredir/webcam.py), whose microphone hears 523 Hz
# and is preferred to the built-in card's, which hears 610 Hz
# (tests/smoke/pulse.sh), and the server with video.html
# and the far end of the call in it. After the boot part_check wants the
# page's checks good, the microphone heard at the far end during it all, and
# the far end to have seen the camera, the screen and one window.
# CALL_CARD=1 (by hand, W61-S10) has a graphics card draw, that of the PC
# the test runs on: what the call costs with one.
# Docs: docs/04-plan/waves/WAVE-60-chat-and-calls.md (S08).
. tests/smoke/pulse.sh
CHAT_FLAGS=--peer
. tests/smoke/alpine-web-host.sh
VOICE_HZ=610 pulse_start "$W"
CLEANUP=pulse_stop
CAMLOG="$W/alpine-video-webcam.log"
python3 tests/smoke/usbredir/webcam.py c920 "$D/eye" 523 > "$CAMLOG" 2>&1 &
SERVERS="$SERVERS $!"
for _ in $(seq 50); do [ -S "$D/eye" ] && break; sleep 0.1; done
QEMU_MORE="-device qemu-xhci,id=xhci -chardev socket,id=peer,path=$D/eye -device usb-redir,chardev=peer,id=eye,bus=xhci.0,port=1 -device virtio-tablet-pci"
if [ -n "${CALL_CARD:-}" ]; then
  QEMU_MORE="$QEMU_MORE -drive file=build/emu-data.img,format=raw,if=virtio,snapshot=on -vga none -device virtio-vga-gl,xres=1024,yres=768"
  SMOKE_VNC=$(mktemp -u "${TMPDIR:-/tmp}/burrow-vnc.XXXXXX")
  export SMOKE_VNC QEMU_DISPLAY=egl-headless
fi
part_check() {
  pulse_stop; CLEANUP=
  cp "$CHATFILES"/far-*.ppm "$W/" 2> /dev/null
  web_checks camera video-call screen window || return 1
  cp "$CHATFILES/far.wav" "$W/video-far.wav"
  python3 tests/smoke/checkwav.py "$W/video-far.wav" story 523:30 || { echo "VIDEO FAIL: what the far end heard"; return 1; }
  for c in camera screen window; do
    grep "^peer saw $c:" "$CHATLOG" || { echo "VIDEO FAIL: the far end never saw the $c"; return 1; }
  done
  echo "VIDEO PASS ($(grep '^check video-call' "$CHATLOG" | cut -d' ' -f4-))"
}
