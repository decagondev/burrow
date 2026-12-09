#!/usr/bin/env bash
# census-git.sh - W34-S01: which system calls does git make? Runs
# tests/git/list.sh on the host under strace -f with the static git of
# build/dev-root (make git) first in PATH, its helpers and templates from
# the same tree: init, add, commit, log, diff, branches and a merge, tags,
# grep, blame, a hundred small files packed by gc, fsck, clones over file://
# and a push, and a clone over dumb HTTP from a python3 http.server on
# 127.0.0.1. Checks the list printed every line, then compares the names of
# git's own calls (every program under build/dev-root; census-own.py leaves
# the host's shell, sed and the server out) with
# tests/regression/census-git.txt:
#
#   new name   -> FAIL: add it to census-git.txt with its Linux number, and
#                 either implement it in kernel/proc or name the slice that
#                 will (kernel/proc's TestCensusGit checks the file)
#   name gone  -> fine (reported, not a failure)
#
# Usage: tests/regression/census-git.sh [build-dir]
set -euo pipefail
B="$(cd "${1:-build}" && pwd)"
D="$B/dev-root"
EXPECT="tests/regression/census-git.txt"
command -v strace >/dev/null || { echo "GIT CENSUS FAIL: strace is not installed"; exit 1; }
[ -x "$D/bin/git" ] || { echo "GIT CENSUS SKIP (make git builds it)"; exit 0; }
WORK="$(mktemp -d /tmp/burrow-git-census.XXXXXX)"
PORT=$((20000 + $$ % 10000))
python3 -m http.server --bind 127.0.0.1 --directory "$WORK" "$PORT" > "$WORK.http.log" 2>&1 &
SERVER=$!
trap 'kill $SERVER 2>/dev/null; rm -rf "$WORK" "$WORK.http.log"' EXIT
for _ in $(seq 50); do curl -fs -o /dev/null "http://127.0.0.1:$PORT/" && break; sleep 0.1; done

PATH="$D/bin:$PATH" GIT_EXEC_PATH="$D/libexec/git-core" GIT_TEMPLATE_DIR="$D/share/git-core/templates" \
  strace -f -qq -o "$B/census-git.strace" sh tests/git/list.sh "$WORK/list" "http://127.0.0.1:$PORT" \
  > "$B/census-git.out" 2>&1 || { echo "GIT CENSUS FAIL: list.sh failed on the host:"; cat "$B/census-git.out"; exit 1; }
cat "$B/census-git.out"
grep -q '^git: list done$' "$B/census-git.out" || { echo "GIT CENSUS FAIL: the list did not finish"; exit 1; }
grep -q '^git: http clone main is ' "$B/census-git.out" || { echo "GIT CENSUS FAIL: no clone over HTTP"; exit 1; }

python3 tests/regression/census-own.py "$B/census-git.strace" "$D/" | sort -u > "$B/census-git.seen"
grep -v '^#' "$EXPECT" | awk 'NF {print $1}' | sort -u > "$B/census-git.expected"
new=$(comm -23 "$B/census-git.seen" "$B/census-git.expected")
gone=$(comm -13 "$B/census-git.seen" "$B/census-git.expected")
if [ -n "$gone" ]; then echo "git census: no longer used: $(echo $gone)"; fi
if [ -n "$new" ]; then
  echo "GIT CENSUS FAIL: new syscalls: $(echo $new)"
  echo "  add them to $EXPECT with their numbers (and implement them or name the slice)"
  exit 1
fi
echo "GIT CENSUS PASS ($(wc -l < "$B/census-git.seen") syscalls; kernel/proc's TestCensusGit checks each is served)"
