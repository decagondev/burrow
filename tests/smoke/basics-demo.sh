#!/bin/sh
# basics-demo.sh - the M50 demo (W50-S05, make basics-demo-smoke): a copy
# of the test root gets /etc/ntp.conf naming the host's NTP server
# (ntp-host.py on a free loopback port, "host"), so svc runs ntpd;
# go-svc.img boots it with the CMOS clock in 2020, the X, GTK, Python and
# Node disks and the tablet, and keys/basics-demo.keys runs the demo. Then
# the host reads /var/log and burrow's screenshot back with debugfs: the
# rotated demo.log.1 and the new demo.log each hold ticks, the newer ones
# later; the PNG decodes at 1024x768; e2fsck.
# Usage: basics-demo.sh <img> <root-test.img> <out-dir> [timeout] (QEMU_EXTRA: the data disks)
# Docs: docs/04-plan/waves/WAVE-50-everyday-basics.md (S05).
set -eu
IMG=$1 ROOT=$2 OUT=$(realpath "$3") TIMEOUT=${4:-600}
PATH="$PATH:/usr/sbin:/sbin"
SMOKE_OUT=${SMOKE_OUT:-$OUT}
. tests/smoke/ports.sh
DISK=$OUT/basics-demo-root.img
W=$OUT/basics-demo-work
rm -rf "$W" && mkdir -p "$W"
cp "$ROOT" "$DISK"
fail() { echo "BASICS DEMO SMOKE FAIL: $*"; exit 1; }
PORT=$(free_port)
printf 'server host:%s\n' "$PORT" > "$W/ntp.conf"
debugfs -w -R "write $W/ntp.conf /etc/ntp.conf" "$DISK" >/dev/null 2>&1
debugfs -w -R "sif /etc/ntp.conf uid 0" "$DISK" >/dev/null 2>&1
debugfs -w -R "sif /etc/ntp.conf gid 0" "$DISK" >/dev/null 2>&1
debugfs -R "stat /etc/ntp.conf" "$DISK" 2>/dev/null | grep -q "Size: " || fail "debugfs did not write /etc/ntp.conf"
python3 tests/smoke/ntp-host.py "$PORT" "$W/ntp.log" "$TIMEOUT" &
NTP=$!
trap 'kill $NTP 2>/dev/null || true' EXIT
for _ in $(seq 100); do grep -q listening "$W/ntp.log" 2>/dev/null && break; sleep 0.1; done
QEMU_EXTRA="-drive file=$DISK,format=raw,if=virtio $QEMU_EXTRA -rtc base=2020-01-02T03:04:05" \
	tests/smoke/smoke.sh "$IMG" tests/smoke/expect/basics-demo.txt "$TIMEOUT" tests/smoke/keys/basics-demo.keys
kill $NTP 2>/dev/null || true
grep -q answered "$W/ntp.log" || fail "the host's NTP server answered nothing"
e2fsck -fn "$DISK" >/dev/null || fail "e2fsck rejects $DISK"
debugfs -R "rdump /var/log $W" "$DISK" >/dev/null 2>&1
debugfs -R "rdump /home/burrow/shots $W" "$DISK" >/dev/null 2>&1
python3 - "$W/log/demo.log.1" "$W/log/demo.log" "$W/shots" <<'PY' || exit 1
import os, re, struct, sys, zlib
old, new, shots = sys.argv[1:]
def ticks(p):
    return [l.strip() for l in open(p) if l.startswith('tick-')]
a, b = ticks(old), ticks(new)
if not a or not b:
    sys.exit('BASICS DEMO SMOKE FAIL: ticks %d rotated, %d new' % (len(a), len(b)))
if a[-1] >= b[0] and not (a[-1] > '2300' and b[0] < '0100'):
    sys.exit('BASICS DEMO SMOKE FAIL: rotated tick %s not before new %s' % (a[-1], b[0]))
names = os.listdir(shots)
if len(names) != 1:
    sys.exit('BASICS DEMO SMOKE FAIL: shots %s' % names)
data = open(os.path.join(shots, names[0]), 'rb').read()
if data[:8] != b'\x89PNG\r\n\x1a\n':
    sys.exit('BASICS DEMO SMOKE FAIL: %s is not a PNG' % names[0])
w, h = struct.unpack('>II', data[16:24])
idat = b''
i = 8
while i < len(data):
    n, kind = struct.unpack('>I4s', data[i:i + 8])
    if kind == b'IDAT':
        idat += data[i + 8:i + 8 + n]
    i += 12 + n
raw = zlib.decompress(idat)
if (w, h) != (1024, 768) or len(raw) != h * (1 + 3 * w):
    sys.exit('BASICS DEMO SMOKE FAIL: screenshot %dx%d, %d bytes' % (w, h, len(raw)))
if not re.match(r'\d{8}-\d{6}\.png$', names[0]) or names[0].startswith('2020'):
    sys.exit('BASICS DEMO SMOKE FAIL: screenshot named %s' % names[0])
print('basics demo: ticks %d rotated, %d new; screenshot %s 1024x768' % (len(a), len(b), names[0]))
PY
echo "BASICS DEMO SMOKE PASS (ntpd's clock in London, date, python3 and node agreeing; cron's ticks rotated; the bar, a notification, a screenshot copied, the lock; e2fsck)"
