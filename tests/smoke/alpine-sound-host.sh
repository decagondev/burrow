# alpine-sound-host.sh - the host's side of alpine.sh's sound part (W60-S03,
# make browser-sound-smoke), sourced by tests/smoke/alpine.sh: the server
# with sound.html (alpine-web-host.sh) and tone.wav for the page to play.
# After the boot part_check wants the page's three checks good and hears in
# QEMU's recording the <audio> element's 440 and 880 Hz, WebAudio's 550 Hz
# together with Burrow's own tone at 330 Hz, and the clip's 700 Hz.
# Docs: docs/04-plan/waves/WAVE-60-chat-and-calls.md (S03).
. tests/smoke/alpine-web-host.sh
cp "$D/tone.wav" "$CHATFILES/tone.wav"
part_check() {
  web_checks audio webaudio clip || return 1
  python3 tests/smoke/checkwav.py "$WAV" tones 1 && python3 tests/smoke/checkwav.py "$WAV" chord 2 550 330 &&
    python3 tests/smoke/checkwav.py "$WAV" chord 1 700 || { echo "BROWSER SOUND FAIL: see checkwav"; return 1; }
  echo "BROWSER SOUND PASS ($(grep '^check webaudio' "$CHATLOG" | cut -d' ' -f4-))"
}
