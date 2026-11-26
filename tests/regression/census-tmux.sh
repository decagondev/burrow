#!/usr/bin/env bash
# census-tmux.sh - W34-S06: which system calls do tmux, fzf, ripgrep and fd
# make? Runs tests/tmux/pty.py under strace -f with build/dev-root's tmux
# and fzf (make tmux fzf): a tmux session on a pty with TERM=linux, split, a
# command in each pane, detached, listed, attached again and killed; fzf
# picking a name from its input by typing. Then tests/tmux/search.sh with rg
# and fd (make rust-tools) on a small tree. Checks every "tx:" line said ok,
# then compares
# the names of their own calls (every program under build/dev-root;
# census-own.py leaves the host's shell and python3 out) with
# tests/regression/census-tmux.txt:
#
#   new name   -> FAIL: add it to census-tmux.txt with its Linux number, and
#                 either implement it in kernel/proc or name the slice that
#                 will (kernel/proc's TestCensusTmux checks the file)
#   name gone  -> fine (reported, not a failure)
#
# Never writes outside build/ and a temporary directory it removes.
# Usage: tests/regression/census-tmux.sh [build-dir]
set -euo pipefail
B="$(cd "${1:-build}" && pwd)"
D="$B/dev-root"
EXPECT="tests/regression/census-tmux.txt"
command -v strace >/dev/null || { echo "TMUX CENSUS FAIL: strace is not installed"; exit 1; }
for t in tmux fzf rg fd; do
  [ -x "$D/bin/$t" ] || { echo "TMUX CENSUS SKIP (make tmux fzf rust-tools build them)"; exit 0; }
done
WORK="$(mktemp -d /tmp/burrow-tmux-census.XXXXXX)"
trap 'rm -rf "$WORK"' EXIT
OUT="$B/census-tmux.out"

strace -f -qq -o "$B/census-tmux.strace" timeout 120 python3 tests/tmux/pty.py "$D/bin" "$WORK" > "$OUT" 2>&1 \
  || { echo "TMUX CENSUS FAIL: pty.py failed on the host:"; cat "$OUT"; exit 1; }
strace -f -qq -o "$B/census-tmux-search.strace" sh tests/tmux/search.sh "$D/bin" "$WORK" < /dev/null >> "$OUT" 2>&1 \
  || { echo "TMUX CENSUS FAIL: search.sh failed on the host:"; cat "$OUT"; exit 1; }
grep -a '^tx: ' "$OUT"
grep -q '^tx: pty done$' "$OUT" || { echo "TMUX CENSUS FAIL: pty.py did not finish"; exit 1; }
grep -q '^tx: search done$' "$OUT" || { echo "TMUX CENSUS FAIL: search.sh did not finish"; exit 1; }
if grep -a '^tx: .*FAIL' "$OUT" > /dev/null; then echo "TMUX CENSUS FAIL: a check failed on the host"; exit 1; fi

{ python3 tests/regression/census-own.py "$B/census-tmux.strace" "$D/"
  python3 tests/regression/census-own.py "$B/census-tmux-search.strace" "$D/"; } | sort -u > "$B/census-tmux.seen"
grep -v '^#' "$EXPECT" | awk 'NF {print $1}' | sort -u > "$B/census-tmux.expected"
new=$(comm -23 "$B/census-tmux.seen" "$B/census-tmux.expected")
gone=$(comm -13 "$B/census-tmux.seen" "$B/census-tmux.expected")
if [ -n "$gone" ]; then echo "tmux census: no longer used: $(echo $gone)"; fi
if [ -n "$new" ]; then
  echo "TMUX CENSUS FAIL: new syscalls: $(echo $new)"
  echo "  add them to $EXPECT with their numbers (and implement them or name the slice)"
  exit 1
fi
echo "TMUX CENSUS PASS ($(wc -l < "$B/census-tmux.seen") syscalls; kernel/proc's TestCensusTmux checks each is served)"
