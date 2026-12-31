# pulse.sh - a sound card's other end for a smoke that records (W60-S04),
# sourced: a PulseAudio of the smoke's own in the folder $1, that nothing
# else on the machine uses. Its sink "room" hears what Burrow plays, into
# $1/room.wav, and its source $PULSE_VOICE is what Burrow's microphone
# hears: a steady 523 Hz (VOICE_HZ), or with VOICE=<file.wav> that file over and over.
# QEMU's -audiodev pa paces both by PulseAudio's clock, as a card does (its
# "none" and "wav" drivers record only silence). pulse_ok says whether the
# machine has what it takes. pulse_stop ends it. QEMU_SOUND is the audiodev
# snd0. Never touches the user's own PulseAudio. Docs: ADR-0022.
pulse_ok() {
  command -v pulseaudio > /dev/null && command -v parec > /dev/null &&
    "${QEMU:-qemu-system-x86_64}" -audiodev help 2>&1 | grep -qx pa
}

pulse_start() {
  PULSE_DIR=$(mktemp -d /tmp/burrow-pulse.XXXXXX)
  local d=$PULSE_DIR tone=
  [ -n "${VOICE:-}" ] || tone=yes
  export PULSE_SERVER="unix:$d/s" PULSE_VOICE=voice.monitor
  HOME=$d XDG_RUNTIME_DIR=$d PULSE_COOKIE=$d/cookie pulseaudio -n --daemonize=no --use-pid-file=no \
    --exit-idle-time=-1 --disallow-exit --log-target=stderr \
    -L "module-native-protocol-unix socket=$d/s auth-anonymous=1" \
    -L "module-null-sink sink_name=room rate=48000" \
    -L "module-null-sink sink_name=voice rate=48000" ${tone:+-L "module-sine sink=voice frequency=${VOICE_HZ:-523}"} 2> "$1/pulse.log" &
  PULSE_PIDS=$!
  for _ in $(seq 50); do pactl info > /dev/null 2>&1 && break; sleep 0.1; done
  pactl info > /dev/null || { echo "pulse.sh: no PulseAudio: FAIL"; tail -5 "$1/pulse.log"; return 1; }
  parec -d room.monitor --latency-msec=20 --file-format=wav "$1/room.wav" & PULSE_PIDS="$PULSE_PIDS $!"
  # PulseAudio hands sound on in blocks of up to two seconds unless a
  # listener asks for less; QEMU does not, so this one does (its
  # module-sine-source never gives less, so a sink's monitor is the source)
  parec -d "$PULSE_VOICE" --latency-msec=10 --raw > /dev/null & PULSE_PIDS="$PULSE_PIDS $!"
  if [ -n "${VOICE:-}" ]; then
    (while paplay --latency-msec=50 -d voice "$VOICE"; do :; done) > /dev/null 2>&1 & PULSE_PIDS="$PULSE_PIDS $!"
  fi
  QEMU_SOUND="-audiodev pa,id=snd0,server=$PULSE_SERVER,out.name=room,out.frequency=48000,in.name=$PULSE_VOICE,in.frequency=48000"
}

pulse_stop() {
  local p
  for p in $(printf '%s\n' $PULSE_PIDS | tac); do kill "$p" 2> /dev/null; wait "$p" 2> /dev/null; done
  rm -rf "${PULSE_DIR:?}"
}
