#!/bin/sh
# alpine-calls-session.sh - the M60 demo's session (W60-S10, make
# calls-demo-smoke): the chat page made a program, which
# tests/smoke/keys/alpine-calls.keys starts from dmenu; music from another
# program (/bin/tone) all the while. The page's titles say how far the call
# is. Never installs anything outside the container.
# Docs: docs/04-plan/waves/WAVE-60-chat-and-calls.md (S10).
. ~/web-lib.sh
web_setup dunst libnotify
$A webapp calls "$S/calls.html" > ~/webapp.log 2>&1 && say webapp made || show ~/webapp.log
/opt/x11/bin/xhello > ~/xhello.log 2>&1 &   # what there is to show
hello=$!
web_title "calls ready" 600 && say calls ready || say "FAIL: not \"calls ready\""
/bin/tone 440 600000 > ~/tone.log 2>&1 &
music=$!
web_title "the host is calling" && say the host is calling || say "FAIL: not \"the host is calling\""
web_title "in the call" && say in the call || say "FAIL: not \"in the call\""
web_title "press F8" && say press F8 || say "FAIL: not \"press F8\""
web_title "showing the screen" 120 && say showing the screen || say "FAIL: not \"showing the screen\""
web_title "pull it out" && say pull it out || say "FAIL: not \"pull it out\""
web_title "the call is over" && say the call is over || say "FAIL: not \"the call is over\""
sleep 6
kill $music 2> /dev/null && say the music played on || show ~/tone.log
while $X -w -t 1 calls > /dev/null 2>&1; do sleep 1; done
say calls closed
kill $hello 2> /dev/null
sleep 3
$A rm > /dev/null 2>&1
say session done
