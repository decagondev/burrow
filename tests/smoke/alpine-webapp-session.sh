#!/bin/sh
# alpine-webapp-session.sh - make webapp-smoke's session (W60-S09):
# burrow-apk webapp makes a program of the host's chat page and refuses what
# is no name or address; tests/smoke/keys/alpine-webapp.keys starts it from
# dmenu, types into it, closes it and starts it again. Never installs
# anything outside the container.
# Docs: docs/04-plan/waves/WAVE-60-chat-and-calls.md (S09).
. ~/web-lib.sh
$A webapp chat "$S/" 2>&1 | sed 's/^/alpine: early: /'
web_setup dunst libnotify
$A webapp ../chat "$S/" 2>&1 | sed 's/^/alpine: /'
$A webapp chat file:///etc/passwd 2>&1 | sed 's/^/alpine: /'
$A webapp chat "$S/ x" 2>&1 | sed 's/^/alpine: /'
$A webapp chat "$S/" > ~/webapp.log 2>&1 && say webapp made || show ~/webapp.log
$X -w -t 300 chat > ~/web.xfocus 2>&1 && say a window of class chat || show ~/web.xfocus
web_title "chat ready" && say chat ready
web_title "chat back" && say chat back
while $X -w -t 1 chat > /dev/null 2>&1; do sleep 1; done
say chat closed
web_title "chat again" && say chat again
while $X -w -t 1 chat > /dev/null 2>&1; do sleep 1; done
say chat closed again
sleep 3
$A rm > /dev/null 2>&1
say session done
