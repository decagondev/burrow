#!/bin/sh
# run-tests.sh - bash's own test suite (W46-S02, make bash-host-tests and
# make bash-tests): runs each tests/run-* script of bash's source tree as
# tests/run-all does (THIS_SH, BUILD_DIR, the helpers recho, zecho, printenv
# and xcase first on PATH, TMPDIR its own), one at a time with a time limit,
# from a writable copy of the tree under <work>. Each script's output goes
# to <work>/out/<script> and its exit status to <work>/out/<script>.exit;
# a "bt: <script> exit <n>" line follows each (to stdout and, with
# BASH_TESTS_PROGRESS set to a file, there too), then "bt: done". The same
# script runs under busybox sh on the host and on Burrow;
# tests/bash/compare.py compares the two outputs script by script. Never
# writes outside <work>.
#
# Usage: tests/bash/run-tests.sh <tests-dir> <helpers-dir> <bash> <work> <limit-s>
# Docs: docs/04-plan/waves/WAVE-46-bash-gnu.md (S02).
set -u
T="$1" H="$2" SH_UNDER_TEST="$3" W="$4" LIMIT="$5"
rm -rf "$W" && mkdir -p "$W/out" "$W/tmp" "$W/home" || exit 1
W="$(cd "$W" && pwd)" H="$(cd "$H" && pwd)"
printf '%s\n' "$W" "$H" "$SH_UNDER_TEST" > "$W/out/.work"   # paths compare.py masks in outputs
# descriptors the caller left open (WSL leaves /dev/ptmx at 10) move the
# numbers bash's {var}> redirections pick: the tests want 3 and up free
for fd in 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19; do eval "exec $fd>&-"; done
cp -R "$T" "$W/tests" || exit 1
cd "$W/tests" || exit 1
for x in run-*; do
  case $x in
  run-all|run-minimal|run-gprof|*.orig|*~) continue ;;
  esac
  (HOME="$W/home" TMPDIR="$W/tmp" THIS_SH="$SH_UNDER_TEST" BUILD_DIR="$H" PATH="$H:$PATH" BASH_TSTOUT="$W/tmp/bashtst" \
    exec sh "./$x") < /dev/null > "$W/out/$x" 2>&1 &
  pid=$!
  # the time limit (busybox has no timeout on every image): a watcher that kills the script
  ( sleep "$LIMIT" & s=$!; trap 'kill $s 2>/dev/null; exit 0' TERM; wait $s && kill $pid 2>/dev/null && echo "$x: over ${LIMIT}s, killed" >> "$W/out/$x" ) &
  w=$!
  wait $pid
  st=$?
  echo "$st" > "$W/out/$x.exit"
  kill $w 2>/dev/null; wait $w 2>/dev/null
  rm -rf "$W/tmp" && mkdir -p "$W/tmp"
  echo "bt: $x exit $st"
  [ -z "${BASH_TESTS_PROGRESS:-}" ] || echo "bt: $x exit $st" >> "$BASH_TESTS_PROGRESS"
done
echo "bt: done"
[ -z "${BASH_TESTS_PROGRESS:-}" ] || echo "bt: done" >> "$BASH_TESTS_PROGRESS"
