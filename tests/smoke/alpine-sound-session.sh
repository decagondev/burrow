#!/bin/sh
# alpine-sound-session.sh - make browser-sound-smoke's session (W60-S03):
# Firefox in dwm on the host's sound.html, run by burrow's ~/.xinitrc with
# its output on /dev/tty1. When the page says that WebAudio plays, Burrow's
# own /bin/tone plays 330 Hz beside it. Never installs anything outside the
# container. Docs: docs/04-plan/waves/WAVE-60-chat-and-calls.md (S03).
. ~/web-lib.sh
web_setup
web_open /sound.html
web_title "sound over another" 600 && say webaudio plays || say sound: no page: FAIL
/bin/tone 330 3500 | sed 's/^tone:/alpine: tone/'
web_title "sound done" && say sound done
wait $web_pid
say firefox closed $?
$A rm > /dev/null 2>&1
say session done
