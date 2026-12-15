#!/usr/bin/env bash
# rdp-demo-smoke.sh - M49's demo (W49-S05, make rdp-demo-smoke): a remote
# desktop on Burrow against the host's rdptestd (user/emu/rdp, TLS with a
# certificate of its own, on the host's loopback only). <img> boots on
# QEMU's user network (the host is 10.0.2.2, "host" in /etc/hosts) and
# tests/smoke/keys/rdp-demo.keys runs tests/rdp/demo.sh in dwm, xfreerdp's
# RemoteApp with the clipboard, a drive and sound, then
# tests/rdp/demo-console.sh, sdl-freerdp full screen on the console.
# Afterwards rdptestd must have seen every step: the app asked for and
# tiled by dwm, its button clicked, "burrow" typed into the dialog, the
# dialog and the app closed, the clipboard both ways, the drive's file
# read and one written, the tone sent, and "logoff" typed on the console.
# The Makefile then checks the recorded tone and the root with e2fsck.
# Needs nothing beyond the host: no internet. Writes only in SMOKE_OUT
# (else the build directory) and a temporary directory it removes.
# Usage: tests/smoke/rdp-demo-smoke.sh <build-dir> <img> [timeout]
set -euo pipefail
B="$(cd "$1" && pwd)" IMG="$2" TIMEOUT="${3:-600}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"   # E32.F01: what this run writes
. tests/smoke/ports.sh
E="$B/emu-root" LIBS="$B/emu-root/lib"
[ -e /lib/ld-musl-x86_64.so.1 ] || { echo "RDP DEMO FAIL: no musl loader on the host (musl-tools)"; exit 1; }
T="$(mktemp -d /tmp/burrow-rdp-demo.XXXXXX)"
PIDS=""
trap 'kill $PIDS 2> /dev/null || true; rm -rf "$T"' EXIT

RT=$(free_port)
env LD_LIBRARY_PATH="$LIBS" "$E/bin/winpr-makecert" -silent -format crt -n CN=host -path "$T" rt > "$W/rdp-demo-makecert.log" 2>&1 ||
  { echo "RDP DEMO FAIL: winpr-makecert made no certificate"; cat "$W/rdp-demo-makecert.log"; exit 1; }
env LD_LIBRARY_PATH="$LIBS" "$E/bin/rdptestd" $RT "$T/rt.crt" "$T/rt.key" > "$W/rdp-demo-rdptestd.log" 2>&1 &
PIDS="$PIDS $!"
for _ in $(seq 100); do (exec 3<> /dev/tcp/127.0.0.1/$RT) 2> /dev/null && break; sleep 0.1; done
(exec 3<> /dev/tcp/127.0.0.1/$RT) 2> /dev/null || { echo "RDP DEMO FAIL: rdptestd does not listen"; cat "$W/rdp-demo-rdptestd.log"; exit 1; }

sed "s|@RT@|$RT|g" tests/smoke/keys/rdp-demo.keys > "$W/rdp-demo.keys"
QEMU_EXTRA="${QEMU_EXTRA:-} -nic user,model=${NIC_MODEL:-e1000}" \
  tests/smoke/smoke.sh "$IMG" tests/smoke/expect/rdp-demo.txt "$TIMEOUT" "$W/rdp-demo.keys"

# What rdptestd saw, in this order for the RemoteApp's steps.
python3 - "$W/rdp-demo-rdptestd.log" << 'EOF'
import re, sys
text = open(sys.argv[1], errors="replace").read()
lines = [l[len("rdptestd: "):] for l in text.splitlines() if l.startswith("rdptestd: ")]
steps = ["rail: exec ||rdpdemo", "rail: app window 480x320 at 64,48", "rail: app moved to ",
         "rail: button clicked, dialog open at ", 'typed "burrow"', "rail: dialog closed",
         "rail: app closed", 'typed "logoff"', "logged off"]
at = 0
for s in steps:
    found = [i for i, l in enumerate(lines) if i >= at and l.startswith(s)]
    if not found:
        sys.exit("RDP DEMO FAIL: rdptestd never said %r after %r" % (s, lines[at - 1] if at else "the start"))
    at = found[0] + 1
moved = re.search(r"rail: app moved to (\d+)x(\d+) at (-?\d+),(-?\d+)", text)
if int(moved.group(1)) < 1000 or int(moved.group(2)) < 700:
    sys.exit("RDP DEMO FAIL: dwm did not tile the app across the screen: " + moved.group(0))
want = ['clipboard: the client pasted the host\'s text',
        'clipboard: the client offered "burrow-to-host"',
        'drive: the client shares "share"',
        'drive: read to-host.txt: "burrow-file" (status 0x00000000)',
        'drive: wrote from-host.txt, 10 bytes (status 0x00000000)',
        'sound: 440 Hz then 880 Hz sent (ok)']
for w in want:
    if w not in lines:
        sys.exit("RDP DEMO FAIL: rdptestd never said: " + w)
print("rdp demo: rdptestd's app tiled at %sx%s, clicked, typed into and closed; clipboard, drive and tone; the console logged off"
      % (moved.group(1), moved.group(2)))
EOF
echo "RDP DEMO PASS (RemoteApp in dwm with the clipboard, a drive and sound; sdl-freerdp on the console)"
