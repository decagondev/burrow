#!/usr/bin/env bash
# ext4_interop.sh - kernel/fs/ext2 against ext3 and ext4 volumes that
# Linux's own driver filled (W57-S01, tests/ext4/make.py): every name with its
# mode, owner, times, links and attributes, and every file by its SHA-256.
# It needs real root for that: sudo without a password (CI), else a VM of a
# stock kernel (virtme-ng's vng and a /boot/vmlinuz-*); without either it
# says it did not run. The package's own tests on mke2fs's volumes are in
# ext2_interop.sh. Then (W57-S02, tests/ext4/cut.py) volumes the driver was
# stopped on while it wrote: what we read with their journals replayed must
# be what is there after e2fsck replayed them, and a volume we replay
# on the disk must be clean. Then (S04) the first volumes again: changed by
# our writer, read and changed by Linux's driver, read and changed by us.
# Skips without e2fsprogs.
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
make 2 -t ext4 -b 4096 # which mke2fs picks by size, and Ubuntu's even at this one (BUG-0293)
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
linux() { # <log> <script> <arguments>...: as real root, the four volumes last
  local log="$1"; shift
  if sudo -n true 2>/dev/null; then
    sudo -n python3 -I "$@" "$work"/[0-3].img >"$work/$log" 2>&1 </dev/null || true
  else
    timeout 900 vng -r "$kernel" --user root --rw "${disks[@]}" -- \
      python3 -I "$@" /dev/vda /dev/vdb /dev/vdc /dev/vdd >"$work/$log" 2>&1 </dev/null || true
  fi
}
churn() { # <seed>: our writer on every volume, then e2fsck, then our own reading in ours-<n>
  for n in 0 1 2 3; do
    "$work/lsext" churn "$work/$n.img" "$1" || fail "writing ${kinds[$n]}"
    e2fsck -fn "$work/$n.img" >"$work/fsck" 2>&1 || { head -50 "$work/fsck"; fail "${kinds[$n]}: e2fsck after our writer (seed $1)"; }
    "$work/lsext" all "$work/$n.img" > "$work/ours-$n" || fail "reading ${kinds[$n]} again"
  done
}
ours_then_linux() { # Linux's driver sees in every volume what we do, and changes it
  rm -f "$work/checked"
  linux check.log "$PWD/tests/ext4/make.py" --check "$work"
  [ -e "$work/checked" ] || { cat "$work/check.log"; fail "Linux's driver could not read what we wrote"; }
  for n in 0 1 2 3; do
    diff "$work/ours-$n" "$work/seen-$n" > "$work/diff" || { head -c 3000 "$work/diff"; fail "${kinds[$n]}: Linux sees other files than we wrote"; }
    "$work/lsext" all "$work/$n.img" > "$work/got" || fail "reading ${kinds[$n]} after Linux"
    diff "$work/lines-$n" "$work/got" > "$work/diff" || { head -c 3000 "$work/diff"; fail "${kinds[$n]}: not what Linux changed"; }
  done
}
churn 1
ours_then_linux
churn 2
# W57-S05: our writer stopped as if the power went, its last commit in the
# journal alone: e2fsck and Linux's driver each replay it, and see what we do.
for n in 0 1 2 3; do
  "$work/lsext" cut "$work/$n.img" 3 || fail "writing ${kinds[$n]} until the cut"
  "$work/lsext" info "$work/$n.img" > "$work/info"
  grep -q ', [1-9][0-9]* transactions to replay$' "$work/info" || { cat "$work/info"; fail "${kinds[$n]}: nothing in our journal"; }
  "$work/lsext" all "$work/$n.img" > "$work/ours-$n" || fail "reading ${kinds[$n]} after the cut"
  cp --sparse=always "$work/$n.img" "$work/judged.img"
  rc=0; e2fsck -y -E journal_only "$work/judged.img" >"$work/fsck" 2>&1 || rc=$?
  [ "$rc" -le 1 ] || { cat "$work/fsck"; fail "${kinds[$n]}: e2fsck cannot replay our journal"; }
  e2fsck -fn "$work/judged.img" >"$work/fsck" 2>&1 || { head -50 "$work/fsck"; fail "${kinds[$n]}: e2fsck after replaying our journal"; }
  "$work/lsext" all "$work/judged.img" > "$work/got" || fail "reading ${kinds[$n]} after e2fsck's replay"
  diff "$work/ours-$n" "$work/got" > "$work/diff" || { head -c 3000 "$work/diff"; fail "${kinds[$n]}: e2fsck's replay gives other files"; }
done
rm -f "$work/judged.img"
ours_then_linux
for n in 0 1 2 3; do
  e2fsck -fn "$work/$n.img" >"$work/fsck" 2>&1 || { head -50 "$work/fsck"; fail "${kinds[$n]}: e2fsck after Linux replayed our journal"; }
done
rm -f "$work"/[0-3].img

rounds=12
small() { # <number> <mke2fs options>: a small journal, which goes round
  truncate -s 48M "$work/$1.img"
  mke2fs -q -F -L "CUT$1" "${@:2}" "$work/$1.img" || fail "mke2fs"
}
small 0 -t ext3 -b 1024 -J size=1
small 1 -t ext4 -b 1024 -J size=1 -O metadata_csum,64bit
small 2 -t ext4 -b 4096 -J size=4
small 3 -t ext4 -b 1024 -J size=1 -O ^metadata_csum,uninit_bg,^64bit
linux cut.log "$PWD/tests/ext4/cut.py" "$work" $rounds
[ -e "$work/cuts-made" ] || { cat "$work/cut.log"; fail "Linux's driver could not be cut off"; }

replayed=0 names=0 orphans=0
for img in "$work"/cut-*.img; do
  cut="$(basename "$img" .img)"
  "$work/lsext" info "$img" > "$work/info" || fail "$cut: mounting it"
  n="$(sed -n 's/.*, \([0-9]*\) transactions to replay$/\1/p' "$work/info")"
  [ "$n" = 0 ] || replayed=$((replayed + 1))
  cp --sparse=always "$img" "$work/judged.img"
  rc=0; e2fsck -fy "$work/judged.img" >"$work/fsck" 2>&1 || rc=$?
  [ "$rc" -le 1 ] || { cat "$work/fsck"; fail "$cut: e2fsck"; }
  "$work/lsext" all "$work/judged.img" > "$work/want" || fail "$cut: reading it after e2fsck"
  sha256sum "$img" > "$work/before"
  "$work/lsext" all "$img" > "$work/got" || fail "$cut: reading it"
  diff "$work/want" "$work/got" > "$work/diff" || { head -c 3000 "$work/diff"; fail "$cut: not what e2fsck's replay gives"; }
  sha256sum -c --quiet "$work/before" || fail "$cut: reading changed the volume"
  names=$((names + $(wc -l < "$work/got")))
  "$work/lsext" replay "$img" > "$work/replay" || fail "$cut: replaying it"
  orphans=$((orphans + $(sed 's/.* \([0-9]*\) orphans.*/\1/' "$work/replay")))
  e2fsck -fn "$img" >"$work/fsck" 2>&1 || { cat "$work/replay" "$work/fsck"; fail "$cut: e2fsck after our replay"; }
  "$work/lsext" all "$img" > "$work/got"
  diff "$work/want" "$work/got" > "$work/diff" || { head -c 3000 "$work/diff"; fail "$cut: replayed on the disk"; }
done
[ "$replayed" -ge $((3 * rounds)) ] || fail "only $replayed of $((4 * rounds)) cut volumes had a journal to replay"
echo "EXT4 INTEROP PASS ($(cat "$work"/lines-* | wc -l) names on 4 volumes of Linux's driver, ext3 and ext4, then written in turns, our journal replayed by both;" \
  "$names on $((4 * rounds)) it was cut off on, $replayed with a journal to replay, $orphans orphans)"
