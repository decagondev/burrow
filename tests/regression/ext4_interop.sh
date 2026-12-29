#!/usr/bin/env bash
# ext4_interop.sh - kernel/fs/ext2 against ext3 and ext4 volumes that
# Linux's own driver filled (W57-S01, tests/ext4/make.py): every name with its
# mode, owner, times, links and attributes, and every file by its SHA-256.
# It needs real root for that: sudo without a password (CI), else a VM of a
# stock kernel (virtme-ng's vng and a /boot/vmlinuz-*); without either it
# says it did not run. The package's own tests on mke2fs's volumes are in
# ext2_interop.sh. Skips without e2fsprogs.
#
# Usage: tests/regression/ext4_interop.sh [build-dir]
set -euo pipefail
B="$(realpath "${1:-build}")"
GO="${GO:-go}"
PATH="$PATH:/usr/sbin:/sbin"
if ! command -v mke2fs >/dev/null || ! command -v e2fsck >/dev/null; then
  echo "EXT4 INTEROP SKIP (install e2fsprogs to run it)"
  exit 0
fi
fail() { echo "EXT4 INTEROP FAIL: $*"; exit 1; }
mkdir -p "$B"
work="$(mktemp -d "$B/ext4-interop.XXXXXX")"
trap 'rm -rf "$work"' EXIT
(cd kernel && "$GO" build -o "$work/lsext" ./cmd/lsext)

kinds=("ext3, 1 KiB blocks" "ext4, 1 KiB blocks" "ext4 as mke2fs makes it" "ext4 without checksums")
make() { # <number> <mke2fs options>
  truncate -s 400M "$work/$1.img"
  mke2fs -q -F -L "LINUX$1" "${@:2}" "$work/$1.img" || fail "mke2fs"
}
make 0 -t ext3 -b 1024
make 1 -t ext4 -b 1024 -O metadata_csum,64bit
make 2 -t ext4
make 3 -t ext4 -b 4096 -O ^metadata_csum,uninit_bg,^64bit

kernel="$(tests/regression/newest_kernel.sh)"
if sudo -n true 2>/dev/null; then
  sudo -n python3 -I tests/ext4/make.py "$work" "$work"/[0-3].img >"$work/make.log" 2>&1 || true
elif [ -n "$kernel" ] && command -v vng >/dev/null; then
  disks=()
  for n in 0 1 2 3; do disks+=(--disk "$work/$n.img"); done
  timeout 600 vng -r "$kernel" --user root --rw "${disks[@]}" -- \
    python3 -I "$PWD/tests/ext4/make.py" "$work" /dev/vda /dev/vdb /dev/vdc /dev/vdd >"$work/make.log" 2>&1 </dev/null || true
else
  echo "EXT4 INTEROP SKIP (Linux's driver needs sudo, or vng and a kernel in /boot)"
  exit 0
fi
[ -e "$work/made" ] || { cat "$work/make.log"; fail "Linux's driver could not fill the volumes"; }

for n in 0 1 2 3; do
  e2fsck -fn "$work/$n.img" >"$work/fsck" 2>&1 || { cat "$work/fsck"; fail "e2fsck rejects Linux's volume $n"; }
  sha256sum "$work/$n.img" > "$work/before"
  "$work/lsext" all "$work/$n.img" > "$work/got" || fail "reading ${kinds[$n]}"
  diff "$work/lines-$n" "$work/got" > "$work/diff" || { head -c 3000 "$work/diff"; fail "${kinds[$n]}: not what Linux shows"; }
  sha256sum -c --quiet "$work/before" || fail "reading changed the volume"
done
echo "EXT4 INTEROP PASS ($(cat "$work"/lines-* | wc -l) names on 4 volumes of Linux's driver, ext3 and ext4)"
