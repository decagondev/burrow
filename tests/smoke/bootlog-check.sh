#!/bin/bash
# bootlog-check.sh <ext2 image> <boots> - the boot logs on a root after
# <boots> boots of it (W51-S03): /var/log/boot.log is the last boot's and
# boot.log.1 .. the ones before, each from the nucleus's first line to the
# power-off, and no more files than boots (five at most).
set -u
img=$1 boots=$2
export PATH="$PATH:/usr/sbin:/sbin"
fail() { echo "BOOTLOG FAIL: $*"; exit 1; }
for ((i = 0; i < boots && i < 5; i++)); do
	name=/var/log/boot.log; [ $i -gt 0 ] && name=$name.$i
	text=$(debugfs -R "cat $name" "$img" 2>/dev/null)
	[ -n "$text" ] || fail "no $name"
	head -1 <<<"$text" | grep -q '^\[nucleus\] hello from the higher half' || fail "$name does not start with the nucleus's first line"
	grep -q 'BURROW:NUCLEUS:OK' <<<"$text" || fail "$name has no BURROW:NUCLEUS:OK"
	grep -q '\[bootlog\] INFO: this boot.s lines in /var/log/boot.log' <<<"$text" || fail "$name has no [bootlog] line"
	grep -q '\[console\] INFO: poweroff' <<<"$text" || fail "$name ends before the power-off"
done
[ $boots -lt 5 ] && debugfs -R "stat /var/log/boot.log.$boots" "$img" 2>&1 | grep -q 'not found' \
	|| { [ $boots -ge 5 ] || fail "boot.log.$boots is there after $boots boots"; }
echo "BOOTLOG PASS ($boots boots' logs on $(basename "$img"), each from the nucleus to the power-off)"
