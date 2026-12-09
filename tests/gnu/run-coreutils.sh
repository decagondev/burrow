#!/bin/bash
# run-coreutils.sh - coreutils' own tests (W46-S04, make gnu-host-tests and
# make gnu-tests): runs each test script of a list with the environment
# coreutils' `make check` gives it (tests/local.mk's TESTS_ENVIRONMENT, its
# values fixed by scripts/gnu-suite.sh in <suite>/coreutils/env.sh), under
# this bash, <jobs> at a time, each killed by coreutils' own timeout after
# <limit-s>. The tree is copied to <work>/tree first, since a test makes its
# directory beside src/. Each test's output goes to <work>/out/<name>.log and
# its exit status (0 pass, 77 skip, 1 fail, 99 hard error, 124 killed) to
# <work>/out/<name>.exit, where <name> is the test's path below tests/ with /
# as -; a "ct: <name> exit <n>" line follows each, then "ct: done". The same
# script runs on the host (PATH: no Perl, busybox's applets, the same static
# GNU tools) and on Burrow; tests/gnu/compare.py compares the two. Never
# writes outside <work>.
#
# Usage: tests/gnu/run-coreutils.sh <suite> <list> <work> <jobs> <limit-s>
# Docs: docs/04-plan/waves/WAVE-46-bash-gnu.md (S04).
set -u
S="$1" LIST="$2" W="$3" J="$4" LIMIT="$5"
rm -rf "$W" && mkdir -p "$W/out" "$W/tmp" || exit 1
W="$(cd "$W" && pwd)" S="$(cd "$S" && pwd)"
cp -R "$S/coreutils" "$W/tree" || exit 1
T="$W/tree"
# descriptors the caller left open (WSL leaves /dev/ptmx at 10)
for fd in 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19; do eval "exec $fd>&-"; done
cd "$T" || exit 1
. tests/lang-default
. tests/envvar-check
TMPDIR="$W/tmp" abs_top_builddir="$T" abs_top_srcdir="$T" abs_srcdir="$T" \
  CONFIG_HEADER="$T/lib/config.h" SHELL="$BASH" PATH="$T/src:$PATH"
export TMPDIR abs_top_builddir abs_top_srcdir abs_srcdir CONFIG_HEADER SHELL PATH
. "$S/coreutils/env.sh"

run_one() {
  local t="$1" n
  n="${t#tests/}"; n="${n//\//-}"; n="${n%.sh}"
  (CU_TEST_NAME="tree,${t//\//-}" fail=0; export CU_TEST_NAME fail
   exec "$T/src/timeout" -k 10 "$LIMIT" "$BASH" "$t" 9>&2) < /dev/null > "$W/out/$n.log" 2>&1
  local st=$?
  echo "$st" > "$W/out/$n.exit"
  echo "ct: $n exit $st"
}

running=0
while read -r t; do
  case $t in ''|'#'*) continue ;; esac
  run_one "$t" &
  running=$((running + 1))
  if [ "$running" -ge "$J" ]; then wait -n; running=$((running - 1)); fi
done < "$LIST"
wait
echo "ct: done"
