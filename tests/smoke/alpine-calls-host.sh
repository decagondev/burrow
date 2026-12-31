# alpine-calls-host.sh - the host's side of alpine.sh's calls part (W60-S10,
# make calls-demo-smoke: the M60 demo), sourced by tests/smoke/alpine.sh. A
# built-in card whose microphone hears 350 Hz (tests/smoke/pulse.sh), a
# Razer headset whose microphone hears 523 Hz and a C920 whose own hears 610,
# both of software
# (tests/smoke/usbredir), and the server that chats and calls. After the
# boot part_check follows the sound through the story: the music alone from
# the built-in card, the music and the caller in the headset, the same from
# the built-in card once the headset is out, and the music alone again; the
# caller hears the headset's microphone and then the webcam's, and sees
# the camera and the screen.
# Docs: docs/04-plan/waves/WAVE-60-chat-and-calls.md (S10).
. tests/smoke/pulse.sh
CHAT_FLAGS=--peer
. tests/smoke/alpine-web-host.sh
VOICE_HZ=350 pulse_start "$W"
CLEANUP=pulse_stop
CAMLOG="$W/alpine-calls-webcam.log" HEADLOG="$W/alpine-calls-headset.log"
python3 tests/smoke/usbredir/webcam.py c920 "$D/eye" 610 > "$CAMLOG" 2>&1 &
SERVERS="$SERVERS $!"
python3 tests/smoke/usbredir/headset.py razer "$D/ear" "$W/calls-headset.wav" > "$HEADLOG" 2>&1 &
SERVERS="$SERVERS $!"
for _ in $(seq 50); do [ -S "$D/eye" ] && [ -S "$D/ear" ] && break; sleep 0.1; done
QEMU_MORE="-device qemu-xhci,id=xhci -chardev socket,id=eye,path=$D/eye -device usb-redir,chardev=eye,bus=xhci.0,port=1 -chardev socket,id=ear,path=$D/ear -device virtio-tablet-pci"
part_check() {
  local f
  pulse_stop; CLEANUP=
  cp "$CHATFILES"/far-*.ppm "$W/" 2> /dev/null
  cp "$CHATFILES/far.wav" "$W/calls-far.wav"
  web_checks take screen goes-on || return 1
  for f in camera screen; do
    grep "^peer saw $f:" "$CHATLOG" || { echo "CALLS FAIL: the caller never saw the $f"; return 1; }
  done
  python3 tests/smoke/checkwav.py "$W/room.wav" story 440:3 440+700:8 440:3 || { echo "CALLS FAIL: the built-in card"; return 1; }
  python3 tests/smoke/checkwav.py "$W/calls-headset.wav" story 440:1 440+700:15 || { echo "CALLS FAIL: the headset"; return 1; }
  python3 tests/smoke/checkwav.py "$W/calls-far.wav" story 523:15 610:8 || { echo "CALLS FAIL: what the caller heard"; return 1; }
  echo "CALLS DEMO PASS ($(grep '^check goes-on' "$CHATLOG" | cut -d' ' -f4-))"
}
