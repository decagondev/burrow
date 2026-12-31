#!/bin/sh
# alpine-chat-session.sh - make chat-smoke's session (W60-S01): Firefox in
# dwm on the host's chat page (tests/smoke/chat/), run by burrow's
# ~/.xinitrc with its output on /dev/tty1 while tests/smoke/keys/
# alpine-chat.keys waits and types. The page says by its title how far it
# is. A line is typed and answered, the server cuts the connection and the
# page comes back by itself, F8 opens the file dialog for ~/report.bin,
# and a second Firefox on the same profile still has the messages.
# Never installs anything outside the container.
# Docs: docs/04-plan/waves/WAVE-60-chat-and-calls.md (S01).
. ~/web-lib.sh
web_setup dunst libnotify
t0=$(date +%s)
web_open /
web_title "chat ready" 600 && say chat ready || say chat: no ready page: FAIL
say "chat ready in $(($(date +%s) - t0)) s"
web_title "chat back" && say chat back
$X -w -t 120 "File Upload - chat back — Mozilla Firefox" > ~/web.xfocus 2>&1 && say file dialog up || show ~/web.xfocus
web_title "chat file sent" && say chat file sent
wait $web_pid
say chat closed $?
web_open /
web_title "chat again" && say chat again
wait $web_pid
say chat closed again $?
$A rm > /dev/null 2>&1
say session done
