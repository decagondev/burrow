#!/bin/sh
# check.sh - W42-S06: lsblk, blkid and findmnt on Burrow, run as root by
# make util-linux-smoke (tests/smoke/keys/util-linux.keys) from the ULTESTS
# partition. Writes machine-readable lines to $1 (on the ext2 root, read
# back on the host with debugfs and checked by tests/utillinux/compare.py
# against the same blkid run on the image files); the tables people read go
# to the console. Never writes a disk but the root's file.
# Usage: sh check.sh <out-file>
out=${1:?usage: check.sh <out-file>}
{
  lsblk -b -P -o NAME,MAJ:MIN,SIZE,RM,RO,TYPE | sed 's/^/lsblk: /'
  lsblk -P -o NAME,FSTYPE,LABEL,UUID,MOUNTPOINT | sed 's/^/lsblkf: /'
  for dev in $(lsblk -n -r -o NAME); do
    blkid -p -o export "/dev/$dev" | grep -v '^DEVNAME=' | sed "s|^|blkid: $dev |"
  done
  blkid | sed 's/^/blkid-all: /'
  findmnt -P -o TARGET,SOURCE,FSTYPE | sed 's/^/findmnt: /'
  # Amiberry's own CD-drive probe (src/osdep/amiberry.cpp): lsblk found, no rom
  lsblk -o NAME,TYPE | grep rom
  echo "amiberry: rc=$?"
} > "$out" 2>&1
lsblk
lsblk -f
findmnt
echo "ul-checks: $(wc -l < "$out") lines"
