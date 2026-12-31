#!/bin/sh
# alpine-video-session.sh - make video-call-smoke's session (W60-S08):
# xhello's coloured window beside Firefox in dwm, which opens the host's
# video.html; how busy the CPUs are is measured during the call. The page's
# titles say when tests/smoke/keys/alpine-video.keys has to choose what is
# shown. Never installs anything outside the container.
# Docs: docs/04-plan/waves/WAVE-60-chat-and-calls.md (S08).
. ~/web-lib.sh
web_setup
/opt/x11/bin/xhello > ~/xhello.log 2>&1 &
hello=$!
$X -w -t 60 xhello > /dev/null 2>&1 && say xhello up || show ~/xhello.log
web_open /video.html
web_title "in a video call" 600 && say in a video call || say video call: none: FAIL
busy() { awk '/^cpu / { t = 0; for (i = 2; i <= 9; i++) t += $i; print t, $5 }' /proc/stat; }
set -- $(busy); sleep 10; set -- "$@" $(busy)
say "the CPUs $((100 - 100 * ($4 - $2) / ($3 - $1))) percent busy in a video call"
web_title "press s" && say press s || say "FAIL: not \"press s\""
web_title "showing the screen" 120 && say showing the screen || say "FAIL: not \"showing the screen\""
web_title "press w" && say press w || say "FAIL: not \"press w\""
web_title "showing the window" 120 && say showing the window || say "FAIL: not \"showing the window\""
web_title "video done" && say video done || say "FAIL: not \"video done\""
wait $web_pid
say firefox closed $?
kill $hello
$A rm > /dev/null 2>&1
say session done
