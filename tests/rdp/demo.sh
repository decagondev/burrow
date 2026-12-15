#!/bin/sh
# demo.sh - M49's RemoteApp in dwm on Burrow (W49-S05, make rdp-demo-smoke;
# started from ~/.xinitrc by tests/smoke/keys/rdp-demo.keys, its lines on
# the console). The host is tests/smoke/rdp-demo-smoke.sh: rdptestd over
# TLS. xfreerdp asks it for an application (/app), with the clipboard, a
# shared drive and sound: rdptestd shows its app, which dwm tiles, and the
# keys file clicks the app's button, types "burrow" into the dialog that
# opens and closes it with Return. Meanwhile this script reads the host's
# clipboard text, offers ours, and waits for the host's file on the drive;
# then the keys file closes the app with dwm's Alt+Shift+C, which ends the
# session. Its log stays in ~/rdp-demo-app.log; never writes outside the home.
# Usage: demo.sh <host> <rdptestd-port>
H=$1 R=$2
dwm &
mkdir -p ~/share && echo burrow-file > ~/share/to-host.txt && rm -f ~/share/from-host.txt
echo "rdp-demo: remoteapp starts"
# no grabs: dwm's Alt+Shift+C must reach dwm
xfreerdp /v:$H:$R /u:burrow /p:rdp-smoke /sec:tls /cert:tofu "/app:program:||rdpdemo" \
	+clipboard /drive:share,$HOME/share /sound:sys:oss,latency:1000 /log-level:WARN \
	-grab-keyboard -grab-mouse < /dev/null > ~/rdp-demo-app.log 2>&1 &
X=$!
echo "rdp-demo: clipboard from the host: $(xclipt get 60)"
xclipt set burrow-to-host && echo "rdp-demo: clipboard offered to the host"
for _ in $(seq 120); do [ -s ~/share/from-host.txt ] && break; sleep 0.5; done
echo "rdp-demo: drive file from the host: $(cat ~/share/from-host.txt 2>&1)"
echo "rdp-demo: app ready"
wait $X
echo "rdp-demo: app exit $?"
echo "rdp-demo: remoteapp do""ne"
