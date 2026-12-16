#!/bin/sh
# time-smoke.sh - local time (W50-S01, make time-smoke): a copy of the test
# root gets /etc/ntp.conf naming the host's NTP server (ntp-host.py on a
# free loopback port, reached as "host"), so svc runs ntpd; go-svc.img
# boots it with the CMOS clock in 2020 and keys/time.keys checks the step,
# the clock written back, the zones and a restart from the CMOS clock.
# tzcheck (user/go/tzcheck) is copied to the disk's /bin for this test only.
# e2fsck after. Usage: time-smoke.sh <img> <root-test.img> <tzcheck> <out-dir> [timeout]
# Docs: docs/04-plan/waves/WAVE-50-everyday-basics.md (S01).
set -eu
IMG=$1 ROOT=$2 TZCHECK=$(realpath "$3") OUT=$(realpath "$4") TIMEOUT=${5:-300}
PATH="$PATH:/usr/sbin:/sbin"
SMOKE_OUT=${SMOKE_OUT:-$OUT}
. tests/smoke/ports.sh
DISK=$OUT/time-root.img
W=$OUT/time-work
rm -rf "$W" && mkdir -p "$W"
cp "$ROOT" "$DISK"
PORT=$(free_port)
printf 'server host:%s\n' "$PORT" > "$W/ntp.conf"
debugfs -w -R "write $W/ntp.conf /etc/ntp.conf" "$DISK" >/dev/null 2>&1
debugfs -w -R "write $TZCHECK /bin/tzcheck" "$DISK" >/dev/null 2>&1
debugfs -w -R "sif /bin/tzcheck mode 0100755" "$DISK" >/dev/null 2>&1
debugfs -w -R "sif /etc/ntp.conf uid 0" "$DISK" >/dev/null 2>&1
debugfs -w -R "sif /etc/ntp.conf gid 0" "$DISK" >/dev/null 2>&1
debugfs -R "stat /etc/ntp.conf" "$DISK" 2>/dev/null | grep -q "Size: " || { echo "TIME SMOKE FAIL: debugfs did not write /etc/ntp.conf"; exit 1; }
python3 tests/smoke/ntp-host.py "$PORT" "$W/ntp.log" "$TIMEOUT" &
NTP=$!
trap 'kill $NTP 2>/dev/null || true' EXIT
for _ in $(seq 100); do grep -q listening "$W/ntp.log" 2>/dev/null && break; sleep 0.1; done
ALLOW_REBOOT=1 QEMU_EXTRA="-drive file=$DISK,format=raw,if=ide,index=1,media=disk -rtc base=2020-01-02T03:04:05" \
	tests/smoke/smoke.sh "$IMG" tests/smoke/expect/time.txt "$TIMEOUT" tests/smoke/keys/time.keys
kill $NTP 2>/dev/null || true
grep -q answered "$W/ntp.log" || { echo "TIME SMOKE FAIL: the host's NTP server answered nothing"; exit 1; }
e2fsck -fn "$DISK" >/dev/null || { echo "TIME SMOKE FAIL: e2fsck rejects $DISK"; exit 1; }
echo "TIME SMOKE PASS (ntpd stepped a 2020 clock, the zones as the host's, the CMOS clock kept over a restart; e2fsck)"
