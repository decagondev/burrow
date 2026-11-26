#!/usr/bin/env bash
# census-nvim.sh - W34-S03: which system calls does Neovim make? Runs
# tests/nvim/census.lua in a headless nvim of build/dev-root (make nvim)
# under strace -f (buffers, swap, undo and shada files, libuv's timers and
# file calls, a job and vim.system, :terminal on a pty, the tree-sitter
# parsers dlopened, msgpack-RPC over a Unix socket, LuaJIT's compiler), then
# tests/nvim/pty.py: nvim's terminal interface on a pty with TERM=linux, a
# line typed and written, a resize. Checks both printed every line, then
# compares the names of nvim's own calls (every program under
# build/dev-root; census-own.py leaves the host's shell and python3 out) with
# tests/regression/census-nvim.txt:
#
#   new name   -> FAIL: add it to census-nvim.txt with its Linux number, and
#                 either implement it in kernel/proc or name the slice that
#                 will (kernel/proc's TestCensusNvim checks the file)
#   name gone  -> fine (reported, not a failure)
#
# Usage: tests/regression/census-nvim.sh [build-dir]
set -euo pipefail
B="$(cd "${1:-build}" && pwd)"
D="$B/dev-root"
EXPECT="tests/regression/census-nvim.txt"
command -v strace >/dev/null || { echo "NVIM CENSUS FAIL: strace is not installed"; exit 1; }
[ -x "$D/bin/nvim" ] || { echo "NVIM CENSUS SKIP (make nvim builds it)"; exit 0; }
[ -x /lib/ld-musl-x86_64.so.1 ] || { echo "NVIM CENSUS SKIP (nvim needs musl's loader: musl-tools)"; exit 0; }
WORK="$(mktemp -d /tmp/burrow-nvim-census.XXXXXX)"
trap 'rm -rf "$WORK"' EXIT
mkdir -p "$WORK/headless" "$WORK/pty"
OUT="$B/census-nvim.out"

NVIM_CENSUS_WORK="$WORK/headless" HOME="$WORK" strace -f -qq -o "$B/census-nvim.strace" \
  "$D/bin/nvim" --headless --clean -c "luafile tests/nvim/census.lua" > "$OUT" 2>&1 \
  || { echo "NVIM CENSUS FAIL: census.lua failed on the host:"; cat "$OUT"; exit 1; }
HOME="$WORK" strace -f -qq -o "$B/census-nvim-pty.strace" \
  python3 tests/nvim/pty.py "$D/bin/nvim" "$WORK/pty" >> "$OUT" 2>&1 \
  || { echo "NVIM CENSUS FAIL: pty.py failed on the host:"; cat "$OUT"; exit 1; }
grep -a '^nv: ' "$OUT"
grep -q '^nv: census done$' "$OUT" || { echo "NVIM CENSUS FAIL: census.lua did not finish"; exit 1; }
grep -q '^nv: pty done$' "$OUT" || { echo "NVIM CENSUS FAIL: pty.py did not finish"; exit 1; }
if grep -a '^nv: .*FAIL' "$OUT"; then echo "NVIM CENSUS FAIL: a check failed on the host"; exit 1; fi

{ python3 tests/regression/census-own.py "$B/census-nvim.strace" "$D/"
  python3 tests/regression/census-own.py "$B/census-nvim-pty.strace" "$D/"; } | sort -u > "$B/census-nvim.seen"
grep -v '^#' "$EXPECT" | awk 'NF {print $1}' | sort -u > "$B/census-nvim.expected"
new=$(comm -23 "$B/census-nvim.seen" "$B/census-nvim.expected")
gone=$(comm -13 "$B/census-nvim.seen" "$B/census-nvim.expected")
if [ -n "$gone" ]; then echo "nvim census: no longer used: $(echo $gone)"; fi
if [ -n "$new" ]; then
  echo "NVIM CENSUS FAIL: new syscalls: $(echo $new)"
  echo "  add them to $EXPECT with their numbers (and implement them or name the slice)"
  exit 1
fi
echo "NVIM CENSUS PASS ($(wc -l < "$B/census-nvim.seen") syscalls; kernel/proc's TestCensusNvim checks each is served)"
