# alpine-call-host.sh - the host's side of alpine.sh's call part (W60-S05,
# make call-smoke), sourced by tests/smoke/alpine.sh: a sound card with a
# microphone that hears 523 Hz (tests/smoke/pulse.sh), the server with
# call.html and the far end of the call in it (--peer). After the boot
# part_check wants the page's checks good, 523 Hz in what arecord wrote and
# in what the far end heard, and the far end's 700 Hz from Burrow's card.
# Docs: docs/04-plan/waves/WAVE-60-chat-and-calls.md (S05).
. tests/smoke/pulse.sh
CHAT_FLAGS=--peer
. tests/smoke/alpine-web-host.sh
pulse_start "$W"
CLEANUP=pulse_stop
part_check() {
  pulse_stop; CLEANUP=
  web_checks loopback microphone call || return 1
  PATH="$PATH:/usr/sbin:/sbin" debugfs -R "dump /home/burrow/mic.wav $W/call-mic.wav" "$ROOT" > /dev/null 2>&1
  python3 tests/smoke/checkwav.py "$W/call-mic.wav" chord 1 523 || { echo "CALL FAIL: what arecord recorded"; return 1; }
  cp "$CHATFILES/far.wav" "$W/call-far.wav"
  python3 tests/smoke/checkwav.py "$W/call-far.wav" chord 15 523 || { echo "CALL FAIL: what the far end heard"; return 1; }
  python3 tests/smoke/checkwav.py "$W/room.wav" chord 15 700 || { echo "CALL FAIL: what Burrow played"; return 1; }
  echo "CALL PASS ($(grep '^check call' "$CHATLOG" | cut -d' ' -f4-))"
}
