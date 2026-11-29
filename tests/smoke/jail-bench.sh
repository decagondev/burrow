#!/usr/bin/env bash
# jail-bench.sh - what a jail costs (W39-S08, make jail-bench): one jail root
# (busybox and user/lat) is written into a copy of <root>; <img>
# (go-svc.img) boots on it and the keys (tests/smoke/keys/jail-bench.keys)
# run lat outside and inside a jail with every namespace and a cgroup, then
# time five jail runs of busybox true; tests/smoke/jail-budgets.py holds the
# numbers to M39's budgets. Not in make test.
#
# Usage: tests/smoke/jail-bench.sh <build-dir> <img> <root.img> [accel]
set -euo pipefail
B="$1" IMG="$2" ROOT="$3" ACCEL_NAME="${4:-tcg}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"
export PATH="$PATH:/usr/sbin:/sbin"
cmds="mkdir /jails
mkdir /jails/b
mkdir /jails/b/bin
mkdir /jails/b/proc
mkdir /jails/b/tmp
mkdir /jails/b/dev
mkdir /jails/b/etc
write $B/busybox /jails/b/bin/busybox
sif /jails/b/bin/busybox mode 0100755
symlink /jails/b/bin/sh /bin/busybox
write $B/user/lat /jails/b/bin/lat
sif /jails/b/bin/lat mode 0100755"
printf '%s\n' "$cmds" | debugfs -w "$ROOT" >/dev/null 2>&1
tests/smoke/smoke.sh "$IMG" tests/smoke/expect/jail-bench.txt 300 tests/smoke/keys/jail-bench.keys
python3 tests/smoke/jail-budgets.py "$W/smoke-jail-bench.log" "$ACCEL_NAME"
