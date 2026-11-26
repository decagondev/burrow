#!/bin/sh
# run-t.sh - a chosen part of git's own test suite (W34-S02, make
# git-host-tests and make git-tests): runs each t/ file named in <list> with
# this shell against the installed git (GIT_TEST_INSTALLED), its trash
# directories under <trash-root>, <jobs> files at a time, each with a time
# limit, and prints every case's TAP line prefixed by its file
# ("t0001-init.sh ok 3 - ..."), then one "gt: <file> exit <n>" line per file
# and "gt: done". The same script runs on the host (under busybox, as
# Burrow does) and on Burrow; tests/git/t-compare.py compares the two.
# With GIT_TESTS_PROGRESS set to a file (Burrow's /dev/tty), a "gt: " line
# per finished file goes there as well. Never writes outside <trash-root>.
#
# Usage: tests/git/run-t.sh <git-build-dir-with-t> <list> <trash-root> <jobs> <limit-s> <installed-bin>
# Docs: docs/04-plan/waves/WAVE-34-dev-tools.md.
set -u
G="$1" LIST="$2" TRASH="$3" JOBS="$4" LIMIT="$5" BIN="$6"
rm -rf "$TRASH" && mkdir -p "$TRASH/out" || exit 1
TRASH="$(cd "$TRASH" && pwd)"
grep -v '^#' "$LIST" | awk 'NF {print $1}' > "$TRASH/all"
total=$(wc -l < "$TRASH/all")
# job j takes lines j, j+JOBS, j+2*JOBS, ...
j=0
while [ "$j" -lt "$JOBS" ]; do
  awk -v j="$j" -v n="$JOBS" '(NR - 1) % n == j' "$TRASH/all" > "$TRASH/part$j"
  (
    while read -r t; do
      # HARNESS_ACTIVE: test-lib writes no results files into the tree;
      # GIT_TEST_CHAIN_LINT=0: the linter is Perl, which Burrow has not
      (cd "$G/t" && HARNESS_ACTIVE=t GIT_TEST_CHAIN_LINT=0 GIT_TEST_INSTALLED="$BIN" exec sh "./$t" --root="$TRASH/$t") > "$TRASH/out/$t" 2>&1 &
      pid=$!
      # the time limit (busybox has no timeout): a watcher that kills the file
      ( sleep "$LIMIT" & s=$!; trap 'kill $s 2>/dev/null; exit 0' TERM; wait $s && kill $pid 2>/dev/null && echo "$t: over ${LIMIT}s, killed" >> "$TRASH/out/$t" ) &
      w=$!
      wait $pid
      echo "$?" > "$TRASH/out/$t.exit"
      kill $w 2>/dev/null; wait $w 2>/dev/null
      rm -rf "$TRASH/$t"
      [ -z "${GIT_TESTS_PROGRESS:-}" ] || echo "gt: $t exit $(cat "$TRASH/out/$t.exit")" >> "$GIT_TESTS_PROGRESS"
    done < "$TRASH/part$j"
  ) &
  j=$((j + 1))
done
wait
while read -r t; do
  grep -E '^(ok|not ok) [0-9]+ ' "$TRASH/out/$t" | sed "s|^|$t |"
  echo "gt: $t exit $(cat "$TRASH/out/$t.exit" 2>/dev/null || echo none)"
done < "$TRASH/all"
echo "gt: done ($total files)"
