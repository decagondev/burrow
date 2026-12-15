#!/usr/bin/env bash
# rdp-smoke.sh - xfreerdp on Burrow against FreeRDP's test servers on the
# host (W49-S02, make rdp-smoke). On the host: an Xvfb of its own showing
# build/x11-root's xhello (which prints every key and button it gets; the
# shadow server sends the root as black whatever its colour), a SAM file with the test user, two FreeRDP shadow
# servers sharing that screen, each with its own certificate (its own
# $HOME), and tests/smoke/rdp-host.py's proxy in front of them with its
# control port, every one on the host's loopback only. Then <img> boots on
# QEMU's user network (the host is 10.0.2.2, "host" in /etc/hosts) and
# tests/smoke/keys/rdp.keys runs tests/rdp/session.sh in dwm: refusals of
# an unknown certificate and a wrong password, a session clicked and typed
# into, and a changed certificate refused. Afterwards xhello must have got
# the click at its place and the keys "burrow" in order, and the proxy
# must have seen four connections, the last to the second server.
# Needs nothing beyond the host: no internet. Writes only in SMOKE_OUT
# (else the build directory) and a temporary directory it removes.
#
# Since W49-S04 the console: <img>'s keys end with sdl-freerdp full screen
# through burrowfb, and <odd-img> (QEMU_EXTRA_ODD) is a second boot at
# fb-smoke's odd mode doing the same as root; xhello must get both clicks
# and the words typed there.
#
# Usage: tests/smoke/rdp-smoke.sh <build-dir> <img> [timeout] [odd-img]
set -euo pipefail
B="$(cd "$1" && pwd)" IMG="$2" TIMEOUT="${3:-600}" ODD_IMG="${4:-}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"   # E32.F01: what this run writes
. tests/smoke/ports.sh
E="$B/emu-root" LIBS="$B/emu-root/lib"
for t in Xvfb xsetroot; do command -v $t > /dev/null || { echo "RDP SMOKE FAIL: $t is not installed"; exit 1; }; done
[ -e /lib/ld-musl-x86_64.so.1 ] || { echo "RDP SMOKE FAIL: no musl loader on the host (musl-tools)"; exit 1; }
T="$(mktemp -d /tmp/burrow-rdp-smoke.XXXXXX)"
PIDS=""
trap 'kill $PIDS 2> /dev/null || true; rm -rf "$T"' EXIT

# The screen the servers share: xhello, which places itself at 20,20.
# (a display number without a lock file: -displayfd hunts from :0 slowly
# where WSLg owns /tmp/.X11-unix)
SD=""
for n in $(seq 70 99); do
  [ -e /tmp/.X$n-lock ] && continue
  Xvfb :$n -screen 0 800x600x24 > "$W/rdp-xvfb.log" 2>&1 &
  PIDS="$PIDS $!"
  for _ in $(seq 50); do DISPLAY=:$n xsetroot -solid '#806040' 2> /dev/null && SD=:$n && break; sleep 0.1; done
  [ -n "$SD" ] && break
done
[ -n "$SD" ] || { echo "RDP SMOKE FAIL: no Xvfb started"; cat "$W/rdp-xvfb.log"; exit 1; }
DISPLAY=$SD "$B/x11-root/bin/xhello" > "$W/rdp-xhello.log" 2>&1 &
PIDS="$PIDS $!"
for _ in $(seq 100); do grep -q 'xhello: exposed' "$W/rdp-xhello.log" && break; sleep 0.1; done

# The test user, the two servers, the proxy.
env LD_LIBRARY_PATH="$LIBS" "$E/bin/winpr-hash" -u burrow -p rdp-smoke -f sam > "$T/sam" ||
  { echo "RDP SMOKE FAIL: winpr-hash made no SAM line"; exit 1; }
PA=$(free_port) PB=$(free_port) PORT=$(free_port) CTRL=$(free_port)
for s in a b; do
  mkdir -p "$T/$s"
  p=$PA; [ $s = b ] && p=$PB
  env -i PATH=/usr/bin:/bin HOME="$T/$s" DISPLAY=$SD LD_LIBRARY_PATH="$LIBS" \
    "$E/bin/freerdp-shadow-cli" /bind-address:127.0.0.1 /port:$p /sam-file:"$T/sam" /sec:nla \
    > "$W/rdp-server-$s.log" 2>&1 &
  PIDS="$PIDS $!"
done
python3 tests/smoke/rdp-host.py "$PORT" "$PA" "$PB" "$CTRL" "$W/rdp-xhello.log" > "$W/rdp-proxy.log" 2>&1 &
PIDS="$PIDS $!"
# W49-S03: rdptestd, the server of the channels (clipboard, drive, sound,
# resizes), with a certificate of its own, TLS only.
RT=$(free_port)
mkdir -p "$T/rt"
env LD_LIBRARY_PATH="$LIBS" "$E/bin/winpr-makecert" -silent -format crt -n CN=host -path "$T/rt" rt > "$W/rdp-makecert.log" 2>&1 ||
  { echo "RDP SMOKE FAIL: winpr-makecert made no certificate"; cat "$W/rdp-makecert.log"; exit 1; }
env LD_LIBRARY_PATH="$LIBS" "$E/bin/rdptestd" $RT "$T/rt/rt.crt" "$T/rt/rt.key" > "$W/rdp-rdptestd.log" 2>&1 &
PIDS="$PIDS $!"
for p in $PA $PB $PORT $CTRL $RT; do
  for _ in $(seq 100); do (exec 3<> /dev/tcp/127.0.0.1/$p) 2> /dev/null && break; sleep 0.1; done
  (exec 3<> /dev/tcp/127.0.0.1/$p) 2> /dev/null || { echo "RDP SMOKE FAIL: nothing listens on $p"; cat "$W"/rdp-server-*.log; exit 1; }
done

# Burrow's run.
sed "s|@PORT@|$PORT|g; s|@CTRL@|$CTRL|g; s|@RT@|$RT|g; s|@PA@|$PA|g" tests/smoke/keys/rdp.keys > "$W/rdp.keys"
QEMU_EXTRA="${QEMU_EXTRA:-} -nic user,model=${NIC_MODEL:-e1000}" \
  tests/smoke/smoke.sh "$IMG" tests/smoke/expect/rdp.txt "$TIMEOUT" "$W/rdp.keys"
# W49-S04: the second boot, sdl-freerdp on the console at the odd mode
if [ -n "$ODD_IMG" ]; then
  sed "s|@CTRL@|$CTRL|g; s|@PA@|$PA|g" tests/smoke/keys/rdp-odd.keys > "$W/rdp-odd.keys"
  QEMU_EXTRA="${QEMU_EXTRA_ODD:-} -nic user,model=${NIC_MODEL:-e1000}" \
    tests/smoke/smoke.sh "$ODD_IMG" tests/smoke/expect/rdp-odd.txt "$TIMEOUT" "$W/rdp-odd.keys"
fi

# What the host's screen got: the tablet's click inside xhello near
# (300,250), and the keys in order.
python3 - "$W/rdp-xhello.log" "$ODD_IMG" << 'EOF'
import re, sys
text = open(sys.argv[1], errors="replace").read()
clicks = [(int(x), int(y)) for x, y in re.findall(r"xhello: button 1 at (\d+),(\d+)", text)]
keys = "".join(re.findall(r"xhello: key (\w)\b", text))
near = [c for c in clicks if abs(c[0] - 300) <= 4 and abs(c[1] - 250) <= 4]
if not near:
    sys.exit("RDP SMOKE FAIL: xhello got no click near 300,250 (got %s)" % clicks)
if "burrow" not in keys:
    sys.exit("RDP SMOKE FAIL: xhello got the keys %r, not burrow" % keys)
print("rdp smoke: the host's xhello got the click at %d,%d and the keys burrow" % near[0])
# W49-S04: the console's clicks at the remote centre, (380,280) in xhello,
# one per boot, and their words after the X session's
centre = [c for c in clicks if abs(c[0] - 380) <= 4 and abs(c[1] - 280) <= 4]
words = ["console"] + (["pitch"] if sys.argv[2] else [])
if len(centre) < len(words):
    sys.exit("RDP SMOKE FAIL: xhello got %d clicks near 380,280 from the console, want %d (got %s)"
             % (len(centre), len(words), clicks))
if not re.search("burrow.*" + ".*".join(words), keys):
    sys.exit("RDP SMOKE FAIL: xhello got the keys %r, not %s after burrow" % (keys, " then ".join(words)))
print("rdp smoke: from the console xhello got %d clicks at the centre and %s" % (len(centre), ", ".join(words)))
EOF
# The proxy: connections to the first server only before the switch (each
# run may connect more than once: FreeRDP tries again), and at least one to
# the second after it.
python3 - "$W/rdp-proxy.log" << 'EOF2'
import sys
lines = [l.strip() for l in open(sys.argv[1]) if l.startswith("proxy: ")]
if "proxy: switched to second" not in lines:
    sys.exit("RDP SMOKE FAIL: the proxy was never switched")
at = lines.index("proxy: switched to second")
before, after = lines[:at], lines[at + 1:]
if "proxy: connection to second" in before or "proxy: connection to first" in after \
        or before.count("proxy: connection to first") < 3 or "proxy: connection to second" not in after:
    sys.exit("RDP SMOKE FAIL: the proxy's connections are wrong: %s" % lines)
print("rdp smoke: %d connections to the first server, %d to the second after the switch"
      % (before.count("proxy: connection to first"), after.count("proxy: connection to second")))
EOF2
# W49-S03: what rdptestd saw: Burrow's clipboard text, the drive's file
# read and one written, the tone sent, and at least two layouts it resized
# the desktop to (dwm's tiles as st opened and closed).
python3 - "$W/rdp-rdptestd.log" << 'EOF3'
import re, sys
text = open(sys.argv[1], errors="replace").read()
want = ['clipboard: the client pasted the host\'s text',
        'clipboard: the client offered "burrow-to-host"',
        'drive: the client shares "share"',
        'drive: read to-host.txt: "burrow-file" (status 0x00000000)',
        'drive: wrote from-host.txt, 10 bytes (status 0x00000000)',
        'sound: 440 Hz then 880 Hz sent (ok)']
for w in want:
    if "rdptestd: " + w not in text:
        sys.exit("RDP SMOKE FAIL: rdptestd never said: " + w)
sizes = re.findall(r"rdptestd: resizing the desktop to (\d+)x(\d+)", text)
if len(set(sizes)) < 2:
    sys.exit("RDP SMOKE FAIL: rdptestd resized the desktop to %s, not two sizes" % sizes)
print("rdp smoke: rdptestd got the clipboard both ways, the drive's files, the tone, and resizes to %s"
      % ", ".join("x".join(s) for s in sizes))
EOF3
echo "RDP SMOKE PASS (NLA session typed and clicked into, wrong password and unknown and changed certificates refused; clipboard, drive, sound and resizes; sdl-freerdp on the console${ODD_IMG:+, and at the odd mode})"
