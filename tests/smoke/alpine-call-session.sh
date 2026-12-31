#!/bin/sh
# alpine-call-session.sh - make call-smoke's session (W60-S05): arecord
# records two seconds of the microphone in the container, then Firefox in
# dwm opens the host's call.html, which calls the host's peer; how busy the
# CPUs are is measured during the call. Never installs anything outside the
# container. Docs: docs/04-plan/waves/WAVE-60-chat-and-calls.md (S05).
. ~/web-lib.sh
web_setup alsa-utils
$A run arecord -q -d 2 -f S16_LE -c 2 -r 44100 ~/mic.wav > ~/arecord.log 2>&1 && say arecord ok || show ~/arecord.log
web_open /call.html
web_title "in a call" 600 && say in a call || say call: none: FAIL
busy() { awk '/^cpu / { t = 0; for (i = 2; i <= 9; i++) t += $i; print t, $5 }' /proc/stat; }
set -- $(busy); sleep 10; set -- "$@" $(busy)
say "the CPUs $((100 - 100 * ($4 - $2) / ($3 - $1))) percent busy in a call"
web_title "call done" && say call done
wait $web_pid
say firefox closed $?
$A rm > /dev/null 2>&1
say session done
