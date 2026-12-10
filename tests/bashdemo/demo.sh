#!/bin/bash
# demo.sh - the M46 demo (W46-S06, make bash-demo-smoke): a bash script
# written as for Linux, run unchanged on the host and as burrow on Burrow.
# It uses bash's own features (arrays, associative arrays, [[ =~ ]],
# mapfile, <(...), a background job waited for with wait -n), GNU's tools
# on a tree it makes (find -printf, sort -V, sed -z, grep -P, gawk), then
# unpacks Lua's pinned tarball with tar xzf, applies lua-banner.patch with
# GNU patch, builds it with make and gcc on every CPU and writes a report.
# Its "bd: " lines must match the host's (tests/go/compare.py -prefix bd);
# "time: " lines are seconds and CPU counts, not compared. Never writes
# outside <work-dir>.
#
# Usage: tests/bashdemo/demo.sh <work-dir> <lua-5.4.9.tar.gz> <lua-banner.patch>
# Docs: docs/04-plan/waves/WAVE-46-bash-gnu.md (S06).
set -euo pipefail
export LC_ALL=C TZ=UTC
umask 022
W=${1:?usage: demo.sh <work-dir> <lua.tar.gz> <lua-banner.patch>}
LUA_TGZ=$(realpath "${2:?lua.tar.gz}")
PATCH=$(realpath "${3:?lua-banner.patch}")
CPUS=$(nproc)
rm -rf "$W" && mkdir -p "$W" && cd "$W"
say() { printf 'bd: %s\n' "$*"; }
say "bash ${BASH_VERSINFO[0]}.${BASH_VERSINFO[1]}"

# --- bash itself -----------------------------------------------------------
fruits=(pear apple fig "passion fruit")
declare -A colour=([pear]=green [apple]=red [fig]=purple ["passion fruit"]=yellow)
mapfile -t sorted < <(printf '%s\n' "${fruits[@]}" | sort)
say "arrays: ${#fruits[@]} items, last '${fruits[-1]}', sorted $(IFS=,; echo "${sorted[*]}")"
pairs=()
for k in "${sorted[@]}"; do pairs+=("$k=${colour[$k]}"); done
say "assoc: ${#colour[@]} keys: ${pairs[*]}"

name=$(basename "$LUA_TGZ")
if [[ $name =~ ^([a-z]+)-([0-9]+)\.([0-9]+)\.([0-9]+)\.tar\.gz$ ]]; then
	say "regex: ${BASH_REMATCH[1]^^} major ${BASH_REMATCH[2]} minor ${BASH_REMATCH[3]} patch ${BASH_REMATCH[4]}"
fi
word=burrow
printf -v padded '%-8s|' "$word"
say "strings: ${word^} ${word//r/R} ${word:1:3} ${#word} '$padded'"
say "arith: $(( 2 ** 20 )) $(( 0x1f + 010 )) $(( 7 % 3 ))"

# Process substitution: what one list has that the other lacks.
say "comm: $(comm -3 <(printf '%s\n' a b c d | sort) <(printf '%s\n' b d e | sort) | tr -d '\t' | paste -sd, -)"

# Background jobs: wait -n returns as each one ends, quickest first.
( sleep 0.2; exit 3 ) &
( sleep 2; exit 5 ) &
st=()
for _ in 1 2; do set +e; wait -n; st+=($?); set -e; done
say "wait -n: ${st[*]}"

# --- GNU's tools on a tree -------------------------------------------------
mkdir -p tree/src/lib tree/doc tree/empty
printf 'alpha\nbeta 123-x\ngamma 45-y\n' > tree/src/a.txt
printf '%s\n' 'id 2024-05-17' 'id 999-z' > tree/src/lib/b.txt
printf 'notes\n' > tree/doc/readme
: > tree/empty/.keep
chmod 0640 tree/src/lib/b.txt
# A directory's size is the file system's (ext2 1024, tmpfs less): files only.
say "find: $(find tree \( -type f -printf '%y:%P:%s:%m\n' \) -o -printf '%y:%P:%m\n' | sort | paste -sd' ' -)"
say "sort -V: $(printf '%s\n' lua-5.4.10 lua-5.4.9 lua-5.3.6 lua-5.10.0 | sort -V | paste -sd' ' -)"
say "sed -z: $(printf 'one\0two\0three\0' | sed -z 's/^t/T/' | tr '\0' ' ')"
say "grep -P: $(grep -rhoP '\d{3}(?=-)' tree | sort | paste -sd, -)"
say "gawk: $(gawk '{ for (i = 1; i <= NF; i++) n[length($i)]++ }
	END { k = asorti(n, idx, "@ind_num_asc"); for (i = 1; i <= k; i++) printf "%s%d=%d", (i > 1 ? " " : ""), idx[i], n[idx[i]] }' tree/src/a.txt tree/src/lib/b.txt)"
say "tar: $(tar --sort=name --mtime=@0 --owner=0 --group=0 --numeric-owner -cf - tree | md5sum | cut -c1-32)"

# --- Lua from its tarball, patched, built on every CPU ---------------------
echo "time: cpus $CPUS"
tar -xzf "$LUA_TGZ"
cd lua-5.4.9
patch -p1 --quiet < "$PATCH"
say "patch: $(grep -c 'patched by tests/bashdemo' src/lua.c) line in src/lua.c"
t0=$SECONDS
make -j"$CPUS" posix MYLDFLAGS=-static > ../lua-build.log 2>&1 || { tail -30 ../lua-build.log; say "lua build FAILED"; exit 1; }
echo "time: lua-make $(( SECONDS - t0 )) s"
mapfile -t objs < <(find src -name '*.o' | sort)
[[ -x src/lua && -x src/luac ]] && say "make: ${#objs[@]} objects, lua and luac built"
say "lua -v: $(./src/lua -v | sed 's/  */ /g')"
say "lua: $(./src/lua -e 'local t = {} for i = 1, 100 do t[#t + 1] = i * i end
	print(#t, t[100], table.concat({("burrow"):byte(1, 3)}, "."))')"
cd ..

# --- the report --------------------------------------------------------------
{
	echo "report of tests/bashdemo/demo.sh"
	printf '%s\n' "${pairs[@]}"
	./lua-5.4.9/src/lua -e 'print(string.format("%.6f", math.pi))'
	find tree -type f -printf '%P\n' | sort
} > report.txt
say "report: $(wc -l < report.txt) lines, sha256 $(sha256sum report.txt | cut -c1-16)"
say done
