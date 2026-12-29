#!/usr/bin/env bash
# disks.sh - the three NTFS disks of make ntfs-smoke (W56-S04), from the
# test volume of kernel/fs/ntfs: "make" unpacks it to <prefix>1.img, to
# <prefix>2.img on a larger disk, and to <prefix>3.img with the mark of a
# volume locked by BitLocker. "check" fails if a byte of them has changed:
# Burrow only reads NTFS.
#
# Usage: tests/ntfs/disks.sh make|check <prefix>
set -euo pipefail
prefix="$2"
volume=kernel/fs/ntfs/testdata/small.ntfs.gz
fill() { # <number>: the disk's bytes as they must be
  gzip -dc "$volume" > "$1"
  case "$2" in
    2) truncate -s 16M "$1" ;;
    3) printf -- '-FVE-FS-' | dd of="$1" bs=1 seek=3 conv=notrunc status=none ;;
  esac
}
for n in 1 2 3; do
  if [ "$1" = make ]; then
    fill "$prefix$n.img" "$n"
  else
    fill "$prefix.want" "$n"
    cmp "$prefix.want" "$prefix$n.img" || { echo "NTFS FAIL: Burrow wrote to disk $n"; exit 1; }
    rm -f "$prefix$n.img" "$prefix.want"
  fi
done
[ "$1" = make ] || echo "NTFS DISKS UNCHANGED"
