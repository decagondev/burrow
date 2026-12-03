#!/usr/bin/env bash
# census-utillinux.sh - W42-S06: which system calls do lsblk, blkid and
# findmnt make? Runs build/dev-root's (make util-linux) on the host under
# the host's strace, the ways make util-linux-smoke runs them: lsblk plain,
# -f, -o with sizes and labels, -J; blkid of every device and of a disk
# image probed (-p); findmnt plain, of one point and as a list. The host
# has its own disks: the calls are what counts, not what they print. Then
# compares them with tests/regression/census-utillinux.txt:
#
#   new name   -> FAIL: add it to census-utillinux.txt with its Linux number,
#                 and either implement it in kernel/proc or name the slice
#                 that will (kernel/proc's TestCensusUtilLinux checks the file)
#   name gone  -> fine (reported, not a failure)
#
# Never writes outside build/ and a temporary directory it removes.
# Usage: tests/regression/census-utillinux.sh [build-dir]
set -euo pipefail
B="$(cd "${1:-build}" && pwd)"
D="$B/dev-root/bin"
EXPECT="$PWD/tests/regression/census-utillinux.txt"
command -v strace >/dev/null || { echo "UTIL-LINUX CENSUS FAIL: strace is not installed"; exit 1; }
[ -x "$D/lsblk" ] || { echo "UTIL-LINUX CENSUS SKIP (make util-linux builds it)"; exit 0; }
[ -f "$B/data.img" ] || { echo "UTIL-LINUX CENSUS FAIL: no $B/data.img (make $B/data.img)"; exit 1; }
WORK="$(mktemp -d /tmp/burrow-utillinux-census.XXXXXX)"
trap 'rm -rf "$WORK"' EXIT
n=0
run() { n=$((n + 1)); strace -f -qq -o "$WORK/trace.$n" "$@" > "$WORK/out.$n" 2>&1 || true; }

run "$D/lsblk"
run "$D/lsblk" -f
run "$D/lsblk" -o NAME,MAJ:MIN,SIZE,RM,RO,TYPE,FSTYPE,LABEL,MOUNTPOINTS -b
run "$D/lsblk" -J
run "$D/blkid"
run "$D/blkid" -p -o export "$B/data.img"
run "$D/findmnt"
run "$D/findmnt" -n -o SOURCE,FSTYPE /
run "$D/findmnt" -l
grep -q NAME "$WORK/out.1" || { echo "UTIL-LINUX CENSUS FAIL: lsblk printed no table:"; cat "$WORK/out.1"; exit 1; }
grep -q 'TYPE=vfat' "$WORK/out.6" || { echo "UTIL-LINUX CENSUS FAIL: blkid -p found no FAT:"; cat "$WORK/out.6"; exit 1; }

cat "$WORK"/trace.* | sed -nE 's/^[0-9]+ +(<\.\.\. ([a-z_0-9]+) resumed>|([a-z_][a-z0-9_]*)\().*/\2\3/p' |
  grep -vx execve | sort -u > "$B/census-utillinux.seen"
grep -v '^#' "$EXPECT" | awk 'NF {print $1}' | sort -u > "$B/census-utillinux.expected"
new=$(comm -23 "$B/census-utillinux.seen" "$B/census-utillinux.expected")
gone=$(comm -13 "$B/census-utillinux.seen" "$B/census-utillinux.expected")
if [ -n "$gone" ]; then echo "util-linux census: no longer used: $(echo $gone)"; fi
if [ -n "$new" ]; then
  echo "UTIL-LINUX CENSUS FAIL: new syscalls: $(echo $new)"
  echo "  add them to $EXPECT with their numbers (and implement them or name the slice)"
  exit 1
fi
echo "UTIL-LINUX CENSUS PASS ($(wc -l < "$B/census-utillinux.seen") syscalls; kernel/proc's TestCensusUtilLinux checks each is served)"
