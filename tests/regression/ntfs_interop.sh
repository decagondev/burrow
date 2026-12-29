#!/usr/bin/env bash
# ntfs_interop.sh - kernel/fs/ntfs against volumes it did not make
# (W56-S04), each file by its SHA-256:
#   1. the package's tests;
#   2. volumes of mkntfs in four cluster sizes, filled by ntfscp;
#   3. volumes Linux's drivers filled (tests/ntfs/make.py) with thousands of
#      names, compressed files and files in thousands of pieces. It needs
#      real root: sudo without a password (CI), else a VM of a stock kernel
#      (virtme-ng's vng and a /boot/vmlinuz-*);
#   4. a volume that Windows made: nps-2009-ntfs1 of Digital Corpora
#      (public domain), 36 MB, downloaded once: the same files plain,
#      compressed and encrypted.
# Says which of them it did without. 2 and 3 need ntfs-3g (CI installs it).
#
# Usage: tests/regression/ntfs_interop.sh [build-dir]
set -euo pipefail
B="$(realpath "${1:-build}")"
GO="${GO:-go}"
CACHE="${NTFS_CACHE:-$HOME/.cache/burrow-ntfs}"
WINDOWS_URL=https://digitalcorpora.s3.amazonaws.com/corpora/drives/nps-2009-ntfs1/ntfs1-gen2.E01
WINDOWS_SHA256=2badead91bef56c80155d7731671ad1d93c08f32cd4ce17566fdf02d5769feea
PATH="$PATH:/usr/sbin:/sbin"
fail() { echo "NTFS INTEROP FAIL: $*"; exit 1; }

out=$(cd kernel && "$GO" test -count=1 -v ./fs/ntfs 2>&1) || { echo "$out"; fail "the package's tests"; }
tests=$(grep -c -- '^--- PASS' <<<"$out")
mkdir -p "$B"
work="$(mktemp -d "$B/ntfs-interop.XXXXXX")"
trap 'rm -rf "$work"' EXIT
(cd kernel && "$GO" build -o "$work/lsntfs" ./cmd/lsntfs)
by_name() { LC_ALL=C sort -k 2; }
same() { # <image> <sums> <what>: every file, and no other but the refused one
  "$work/lsntfs" sum "$1" 2>/dev/null | grep -v '^refused  program.exe$' | by_name > "$work/got" || fail "reading $3"
  by_name < "$2" | diff - "$work/got" > "$work/diff" || { head -20 "$work/diff"; fail "$3"; }
}

copied="mkntfs and ntfscp not tried: no ntfs-3g"
linux="Linux's drivers not tried: they need ntfs-3g, and sudo, or vng and a kernel in /boot"
if command -v mkntfs >/dev/null && command -v ntfscp >/dev/null; then
  for cluster in 512 4096 65536 2097152; do
    img="$work/mkntfs-$cluster.img"
    truncate -s 3G "$img" # mkntfs wants many clusters, however large
    mkntfs -F -q -c "$cluster" "$img" >/dev/null 2>&1 || fail "mkntfs"
    : > "$work/sums"
    for i in $(seq 1 40); do
      seq 1 $((i * i * 40)) > "$work/file"
      ntfscp -f -q "$img" "$work/file" "copied file number $i.txt" >/dev/null 2>&1 || fail "ntfscp"
      printf '%s  %s\n' "$(sha256sum < "$work/file" | cut -d' ' -f1)" "copied file number $i.txt" >> "$work/sums"
    done
    same "$img" "$work/sums" "mkntfs's volume with clusters of $cluster"
  done
  copied="ntfscp's files in 4 cluster sizes"

  kernel="$(find /boot -name 'vmlinuz-*' 2>/dev/null | sort | tail -n 1)"
  for cluster in 4096 1024; do
    img="$work/linux-$cluster.img"
    truncate -s 300M "$img"
    mkntfs -F -q -c "$cluster" "$img" >/dev/null 2>&1 || fail "mkntfs"
    rm -f "$work/made" "$work/ntfs3"
    if sudo -n true 2>/dev/null; then
      sudo -n python3 -I tests/ntfs/make.py "$img" "$work" big > "$work/make.log" 2>&1 || true
    elif [ -n "$kernel" ] && command -v vng >/dev/null; then
      timeout 300 vng -r "$kernel" --user root --rw --disk "$img" -- \
        python3 -I "$PWD/tests/ntfs/make.py" /dev/vda "$work" big > "$work/make.log" 2>&1 </dev/null || true
    else
      break
    fi
    [ -e "$work/made" ] || { cat "$work/make.log"; fail "Linux's drivers could not fill a volume"; }
    same "$img" "$work/sums" "Linux's files in clusters of $cluster"
    linux="$(wc -l < "$work/sums") files of ntfs-3g$([ -e "$work/ntfs3" ] && echo " and ntfs3") in 2 cluster sizes"
  done
fi

windows="Windows' volume not tried: no download"
e01="$CACHE/ntfs1-gen2.E01"
if [ ! -f "$e01" ]; then
  mkdir -p "$CACHE"
  curl -fsSL --retry 3 -m 300 -o "$e01.part" "$WINDOWS_URL" && mv "$e01.part" "$e01" || rm -f "$e01.part"
fi
if [ -f "$e01" ]; then
  echo "$WINDOWS_SHA256  $e01" | sha256sum -c --quiet - || fail "$e01 is not the volume it should be"
  python3 -I tests/ntfs/e01.py "$e01" "$work/windows.img"
  "$work/lsntfs" sum "$work/windows.img" > "$work/got" 2>/dev/null || fail "reading Windows' volume"
  part() { grep "  $1/" "$work/got" | sed "s,  $1/,  ,"; }
  [ "$(part RAW | wc -l)" -eq 5 ] || fail "5 plain files expected"
  diff <(part RAW) <(part Compressed) || fail "files Windows compressed"
  [ "$(grep -c '^refused  Encrypted/' "$work/got")" -eq 5 ] || fail "files Windows encrypted are not refused"
  # the published listing (ntfs1-gen2.xml) has the same MD5 for this one
  [ "$("$work/lsntfs" cat "$work/windows.img" RAW/logfile1.txt | md5sum | cut -d' ' -f1)" = be2828dda150f19edf9a0fc87e3ab640 ] ||
    fail "a file in thousands of pieces"
  windows="Windows' own volume, plain, compressed and encrypted"
fi
echo "NTFS INTEROP PASS ($tests tests; $copied; $linux; $windows)"
