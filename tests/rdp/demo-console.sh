#!/bin/sh
# demo-console.sh - M49's console half (W49-S05, make rdp-demo-smoke):
# sdl-freerdp full screen through burrowfb, no X, on the same rdptestd as
# demo.sh's RemoteApp, as burrow (in video and input). rdptestd draws its
# desktop; the keys file checks it by pixel and types "logoff", which ends
# the session as a Windows logoff would, and sdl-freerdp exits. Its log
# stays in ~/rdp-demo-console.log.
# Usage: demo-console.sh <host> <rdptestd-port>
H=$1 R=$2
echo "rdp-demo: console starts"
sdl-freerdp /v:$H:$R /u:burrow /p:rdp-smoke /sec:tls /cert:tofu /f /log-level:WARN \
	< /dev/null > ~/rdp-demo-console.log 2>&1
echo "rdp-demo: console exit $?"
echo "rdp-demo: console do""ne"
