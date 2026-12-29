#!/bin/bash
# fsbench.sh <work-dir> <lua.tar.gz> <label> [disk] - W47-S01: small-file
# steps timed in <work-dir>: 500 empty files created, 500 files of 4 KiB
# written, 500 stats, a chmod and a touch of 500, 200 directories made,
# all removed, a sync, Lua's source unpacked and listed, 100 files
# written with an fsync each (W57-S07), Lua removed, a sync.
# Each step prints "fsb: <label> <step> <ms> <reads> <writes> <flushes>
# <disk-ms>", the last four from /sys/block/<disk>/stat's change over the
# step (zeros without a disk), read by tests/smoke/fs-budgets.py. The same
# script on the host and on Burrow; never writes outside <work-dir>.
# Docs: docs/04-plan/waves/WAVE-47-ext2-speed.md (S01).
set -u
dir=$1/fsb tgz=$2 label=$3 disk=${4:-}
N=500

# counters: reads writes flushes disk-ms, from the disk's stat file
counters() {
	if [ -n "$disk" ] && [ -r "/sys/block/$disk/stat" ]; then
		read -r r _ _ rt w _ _ wt _ _ _ _ _ _ _ f ft < "/sys/block/$disk/stat"
		echo "$r $w $f $((rt + wt + ft))"
	else
		echo "0 0 0 0"
	fi
}
begin() { c0=($(counters)); t0=${EPOCHREALTIME/./}; }
step() {
	local t1=${EPOCHREALTIME/./} c1=($(counters))
	echo "fsb: $label $1 $(( (t1 - t0) / 1000 )) $((c1[0] - c0[0])) $((c1[1] - c0[1])) $((c1[2] - c0[2])) $((c1[3] - c0[3]))"
}

mkdir -p "$dir" && cd "$dir" || exit 1
s=$(printf '%4096s' x)
begin; for ((i = 0; i < N; i++)); do : > f$i; done; step create
begin; for ((i = 0; i < N; i++)); do printf '%s' "$s" > g$i; done; step write4k
begin; for ((i = 0; i < N; i++)); do [[ -e f$i ]]; done; step stat
begin; chmod 600 f*; step chmod
begin; touch -m -d @0 g*; step touch
begin; mkdir d{0..199}; step mkdir
begin; rm -f f* g*; rmdir d*; step unlink
begin; sync; step sync
begin; tar xzf "$tgz"; step untar
begin; find lua-* > /dev/null; step find
begin; for ((i = 0; i < 100; i++)); do dd if=/dev/zero of=h$i bs=4k count=1 conv=fsync 2> /dev/null; done; step fsync
begin; rm -rf lua-*; step rmtree
begin; sync; step sync2
cd / && rm -rf "$dir"
echo "fsb: $label done 0 0 0 0 0"
