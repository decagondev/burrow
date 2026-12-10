#!/bin/bash
# bench.sh - bash and GNU's tools timed (W46-S06, make bash-bench): bash's
# start-up (bash -c : 100 times), a fork-and-wait loop (1000 subshells),
# a pipeline of GNU tools over a 2 million line file (sort, uniq, gawk,
# grep, sed) and tar xzf of Lua's source tree 20 times. The same script on
# the host and on Burrow; each result is a "bench: <name> <milliseconds>"
# line, read by tests/smoke/bash-budgets.py. Never writes outside <work-dir>.
#
# Usage: tests/bashdemo/bench.sh <work-dir> <lua-5.4.9.tar.gz>
# Docs: docs/04-plan/waves/WAVE-46-bash-gnu.md (S06).
set -euo pipefail
export LC_ALL=C
W=${1:?usage: bench.sh <work-dir> <lua.tar.gz>}
LUA_TGZ=$(realpath "${2:?lua.tar.gz}")
rm -rf "$W" && mkdir -p "$W" && cd "$W"
ms() { local t=${EPOCHREALTIME/./}; echo $(( t / 1000 )); }

# timed <name> <function>: one "bench:" line.
timed() {
	local name=$1 t0
	t0=$(ms)
	"$2" > "$name.log" 2>&1 || { tail -20 "$name.log"; echo "bench: $name FAILED"; exit 1; }
	echo "bench: $name $(( $(ms) - t0 ))"
}

starts() { for ((i = 0; i < 100; i++)); do bash -c :; done; }
forks() { for ((i = 0; i < 1000; i++)); do ( exit 0 ); done; }
pipeline() {
	sort -k1,1n big.txt | uniq -c | gawk '{ s += $1 } END { print s }' > /dev/null
	grep -c '^7' big.txt > /dev/null
	sed 's/ /,/' big.txt | gawk -F, '$1 % 7 == 0 { n++ } END { print n }' > /dev/null
}
untar() { for ((i = 0; i < 20; i++)); do mkdir "t$i" && tar -xzf "$LUA_TGZ" -C "t$i"; done; }

echo "bench: cpus $(nproc)"
seq 1 2000000 | gawk '{ print $1 % 1000, $1 }' > big.txt
timed bash-start starts
timed fork-wait forks
timed gnu-pipeline pipeline
timed tar-xzf untar
echo "bench: done 0"
