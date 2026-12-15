#!/usr/bin/env bash
# rdp-bench.sh - what a remote desktop costs on Burrow (W49-S04, make
# rdp-bench; not in make test). rdptestd in bench mode (RDPTESTD_BENCH)
# moves a bar for 10 s, counting the frames the client acknowledges, then
# times ten keys from their arrival to the acknowledgement of the frame
# that answers each. First the host's own run: build/emu-root's xfreerdp
# through musl's loader on an Xvfb of its own, its keys sent by xdotool.
# Then <img> (go-dev.img with the X and EMUDATA disks) runs the same
# xfreerdp in dwm, its keys sent by tests/smoke/keys/rdp-bench.keys, and
# tests/smoke/rdp-budgets.py compares the two. The servers listen on the
# host's loopback only. Writes only in SMOKE_OUT (else the build directory)
# and a temporary directory it removes.
# Usage: tests/smoke/rdp-bench.sh <build-dir> <img> <accel>
set -euo pipefail
B="$(cd "$1" && pwd)" IMG="$2" ACCEL_NAME="${3:-tcg}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"
. tests/smoke/ports.sh
E="$B/emu-root" LIBS="$B/emu-root/lib"
for t in Xvfb xdotool; do command -v $t > /dev/null || { echo "RDP BENCH FAIL: $t is not installed"; exit 1; }; done
T="$(mktemp -d /tmp/burrow-rdp-bench.XXXXXX)"
PIDS=""
trap 'kill $PIDS 2> /dev/null || true; rm -rf "$T"' EXIT
env LD_LIBRARY_PATH="$LIBS" "$E/bin/winpr-makecert" -silent -format crt -n CN=host -path "$T" rt > /dev/null 2>&1 ||
  { echo "RDP BENCH FAIL: winpr-makecert made no certificate"; exit 1; }
serve() { # serve <log>: a bench server on a free port, which it prints
  local port; port=$(free_port)
  RDPTESTD_BENCH=10 LD_LIBRARY_PATH="$LIBS" "$E/bin/rdptestd" "$port" "$T/rt.crt" "$T/rt.key" > "$1" 2>&1 &
  PIDS="$PIDS $!"
  for _ in $(seq 100); do (exec 3<> /dev/tcp/127.0.0.1/$port) 2> /dev/null && break; sleep 0.1; done
  echo "$port"
}
wait_line() { # wait_line <log> <text> <tenths>
  for _ in $(seq "$3"); do grep -q "$2" "$1" && return 0; sleep 0.1; done
  return 1
}

# The host: an Xvfb of its own (a display number without a lock file).
SD=""
for n in $(seq 70 99); do
  [ -e /tmp/.X$n-lock ] && continue
  Xvfb :$n -screen 0 1024x768x24 > "$W/rdp-bench-xvfb.log" 2>&1 &
  PIDS="$PIDS $!"
  for _ in $(seq 50); do DISPLAY=:$n xdotool getdisplaygeometry > /dev/null 2>&1 && SD=:$n && break; sleep 0.1; done
  [ -n "$SD" ] && break
done
[ -n "$SD" ] || { echo "RDP BENCH FAIL: no Xvfb started"; exit 1; }
HL="$W/rdp-bench-host.log"
HP=$(serve "$HL")
DISPLAY=$SD LD_LIBRARY_PATH="$LIBS" /lib/ld-musl-x86_64.so.1 "$E/bin/xfreerdp" /v:127.0.0.1:$HP /u:b /p:b \
  /sec:tls /cert:ignore /size:800x600 /log-level:WARN > "$W/rdp-bench-client.log" 2>&1 &
CP=$!
PIDS="$PIDS $CP"
wait_line "$HL" "bench: keys ready" 300 || { echo "RDP BENCH FAIL: the host's run never got to its keys"; cat "$HL"; exit 1; }
for k in $(seq 10); do
  DISPLAY=$SD xdotool key a
  wait_line "$HL" "bench: key $k:" 50 || { echo "RDP BENCH FAIL: the host's key $k was never answered"; cat "$HL"; exit 1; }
done
kill $CP 2> /dev/null || true
grep "bench:" "$HL"

# Burrow.
BL="$W/rdp-bench-burrow.log"
BP=$(serve "$BL")
sed "s|@RT@|$BP|g" tests/smoke/keys/rdp-bench.keys > "$W/rdp-bench.keys"
QEMU_EXTRA="${QEMU_EXTRA:-} -nic user,model=${NIC_MODEL:-e1000}" \
  tests/smoke/smoke.sh "$IMG" tests/smoke/expect/rdp-bench.txt 300 "$W/rdp-bench.keys"
grep "bench:" "$BL"
python3 tests/smoke/rdp-budgets.py "$HL" "$BL" "$ACCEL_NAME"
