#!/bin/sh
# console.sh - sdl-freerdp full screen on Burrow's console, no X, through
# SDL's burrowfb (W49-S04, make rdp-smoke; typed on the console by
# tests/smoke/keys/rdp.keys and rdp-odd.keys). It logs in with NLA to the
# host's first shadow server (xhello's screen) and waits while the keys
# file clicks and types into it, until the host's control port says
# xhello got <word> (tests/smoke/rdp-host.py's /keys), then ends the
# client. Its log stays in ~/rdp-console.log. Never writes outside the home.
# Usage: console.sh <host> <port> <control-port> <word>
H=$1 P=$2 C=$3 WORD=$4
/opt/emu/bin/sdl-freerdp /v:$H:$P /u:burrow /p:rdp-smoke /sec:nla /cert:tofu /size:800x600 /f /log-level:WARN \
	< /dev/null > ~/rdp-console.log 2>&1 &
S=$!
echo "rdp: console starts"
for _ in $(seq 480); do
	wget -q -O - "http://$H:$C/keys" 2> /dev/null | grep -q "$WORD" && break
	kill -0 $S 2> /dev/null || break
	sleep 0.5
done
echo "rdp: console keys at the host $(wget -q -O - "http://$H:$C/keys" 2> /dev/null | grep -c "$WORD")"
kill $S 2> /dev/null
wait $S
echo "rdp: console do""ne"
