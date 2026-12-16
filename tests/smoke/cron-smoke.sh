#!/bin/sh
# cron-smoke.sh - scheduled jobs and log rotation (W50-S02, make
# cron-smoke): go-svc.img boots a copy of the test root (svc runs crond)
# and keys/cron.keys checks root's and burrow's jobs, the refusals and six
# forced rotations; then the host reads /var/log back with debugfs: four
# rotated files kept, the newest plain (delaycompress), the rest gzip
# files that gunzip -t accepts, each holding one of the logger lines; and
# e2fsck. Usage: cron-smoke.sh <img> <root-test.img> <out-dir> [timeout]
# Docs: docs/04-plan/waves/WAVE-50-everyday-basics.md (S02).
set -eu
IMG=$1 ROOT=$2 OUT=$(realpath "$3") TIMEOUT=${4:-420}
PATH="$PATH:/usr/sbin:/sbin"
DISK=$OUT/cron-root.img
W=$OUT/cron-work
rm -rf "$W" && mkdir -p "$W"
cp "$ROOT" "$DISK"
QEMU_EXTRA="-drive file=$DISK,format=raw,if=ide,index=1,media=disk" \
	tests/smoke/smoke.sh "$IMG" tests/smoke/expect/cron.txt "$TIMEOUT" tests/smoke/keys/cron.keys
e2fsck -fn "$DISK" >/dev/null || { echo "CRON SMOKE FAIL: e2fsck rejects $DISK"; exit 1; }
debugfs -R "rdump /var/log $W" "$DISK" >/dev/null 2>&1
L=$W/log
fail() { echo "CRON SMOKE FAIL: $*"; exit 1; }
[ -f "$L/messages.1" ] && ! [ -e "$L/messages.5.gz" ] && ! [ -e "$L/messages.1.gz" ] || fail "rotated files: $(ls "$L")"
grep -q line-6 "$L/messages.1" || fail "messages.1 lacks the last rotation's line"
n=5
for i in 2 3 4; do
	gunzip -t "$L/messages.$i.gz" || fail "messages.$i.gz is not a gzip file"
	gunzip -c "$L/messages.$i.gz" | grep -q "line-$n" || fail "messages.$i.gz lacks line-$n"
	n=$((n - 1))
done
grep -q after-rotation "$L/messages" || fail "syslogd did not write into the new messages"
echo "CRON SMOKE PASS (root's and burrow's jobs at their minutes, refusals, four rotations kept and compressed; e2fsck)"
