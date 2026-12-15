#!/bin/sh
# session.sh - xfreerdp in dwm on Burrow against the host's test servers
# (W49-S02, make rdp-smoke; started from ~/.xinitrc by
# tests/smoke/keys/rdp.keys, its lines on the console). The host is
# tests/smoke/rdp-smoke.sh: two FreeRDP shadow servers, each with a
# certificate of its own, behind tests/smoke/rdp-host.py's proxy on <port>.
#   1. /cert:deny with no certificate known: refused;
#   2. a wrong password: NLA's logon failure (and the certificate kept by TOFU);
#   3. the session: the keys file waits for the host's picture by pixel,
#      clicks and types into it, and closes it with dwm's Alt+Shift+C;
#   4. the proxy switched to the second server, whose certificate differs:
#      TOFU refuses it with no one to ask.
#   5. (W49-S03) the channels, against rdptestd on <rdptestd-port> over TLS:
#      the host's clipboard text read here with xclipt, ours offered back,
#      a drive shared (the host reads to-host.txt, writes from-host.txt),
#      the host's tone through /dev/dsp, and dwm's tiles resizing the
#      desktop (the keys file opens and closes an st, then closes xfreerdp).
# Each run's log stays in ~/rdp-*.log. Never writes outside the home.
# Usage: session.sh <host> <port> <control-port> <rdptestd-port>
H=$1 P=$2 C=$3 R=$4
O="/v:$H:$P /u:burrow /sec:nla /size:800x600"
run() { # run <name> <xfreerdp arguments>: its exit status and FreeRDP's verdict
	n=$1
	shift
	xfreerdp $O "$@" < /dev/null > ~/rdp-$n.log 2>&1
	s=$?
	# FreeRDP's verdict in words of our own: smoke.sh fails a boot on any
	# line with FAIL in capitals, and ERRCONNECT_LOGON_FAILURE has it
	why="(no verdict)"
	grep -q ERRCONNECT_LOGON_FAILURE ~/rdp-$n.log && why="logon refused"
	grep -q 'certificate not trusted' ~/rdp-$n.log && why="certificate not trusted"
	echo "rdp: $n exit $s $why"
}
dwm &
run deny /p:rdp-smoke /cert:deny /log-level:WARN
run wrong /p:wrong /cert:tofu /log-level:WARN
echo "rdp: session starts"
# no grabs: dwm's Alt+Shift+C must reach dwm, not the host
run session /p:rdp-smoke /cert:tofu /log-level:INFO -grab-keyboard -grab-mouse
grep -q 'Remote framebuffer format' ~/rdp-session.log && echo "rdp: session had a framebuffer"
wget -q -O /dev/null "http://$H:$C/switch" && echo "rdp: proxy switched"
run changed /p:rdp-smoke /cert:tofu /log-level:WARN
# BUG-0213: no run may warn that TCP_USER_TIMEOUT was refused
echo "rdp: user timeout refusals $(cat ~/rdp-*.log | grep -c TCP_USER_TIMEOUT)"
echo "rdp: channels start"
mkdir -p ~/share && echo burrow-file > ~/share/to-host.txt && rm -f ~/share/from-host.txt
xfreerdp /v:$H:$R /u:burrow /p:rdp-smoke /sec:tls /cert:tofu /size:800x600 /dynamic-resolution \
	+clipboard /drive:share,$HOME/share /sound:sys:oss,latency:1000 /log-level:WARN -grab-keyboard -grab-mouse \
	< /dev/null > ~/rdp-channels.log 2>&1 &
X=$!
echo "rdp: clipboard from the host: $(xclipt get 60)"
xclipt set burrow-to-host && echo "rdp: clipboard offered to the host"
for _ in $(seq 120); do [ -s ~/share/from-host.txt ] && break; sleep 0.5; done
echo "rdp: drive file from the host: $(cat ~/share/from-host.txt 2>&1)"
echo "rdp: channels ready"
wait $X
echo "rdp: channels exit $?"
echo "rdp: session do""ne"
