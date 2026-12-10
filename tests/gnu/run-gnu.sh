#!/bin/bash
# run-gnu.sh - a GNU package's own tests (W46-S05, make gnu-host-tests and
# make gnu-tests with GNU_TESTS_PKG): coreutils through run-coreutils.sh
# (S04); the others from <suite>/<pkg> as scripts/gnu-suite-pkg.sh made it,
# each test as that package's make check runs it: automake's with te.sh's
# environment under this bash (a C helper run as itself), gawk's as a
# target of its test/Makefile (a pass leaves no _<name> behind), tar's as
# one autotest case in a directory of its own. <jobs> at a time, each
# killed by timeout after <limit-s>. The tree is copied to <work>/tree
# first. Each test's output goes to <work>/out/<name>.log and its exit
# status (0 pass, 77 skip, 99 hard error, 124 killed, else a failure) to
# <work>/out/<name>.exit; a "ct: <name> exit <n>" line follows each, then
# "ct: done". Same script on the host and on Burrow; tests/gnu/compare.py
# compares the two. Never writes outside <work>.
#
# Usage: tests/gnu/run-gnu.sh <suite> <pkg> <list> <work> <jobs> <limit-s>
# Docs: docs/04-plan/waves/WAVE-46-bash-gnu.md (S04, S05).
set -u
S="$1" P="$2" LIST="$3" W="$4" J="$5" LIMIT="$6"
[ "$P" = coreutils ] && exec "$BASH" "$(dirname "$0")/run-coreutils.sh" "$S" "$LIST" "$W" "$J" "$LIMIT"
# a test may leave a directory it made read-only
[ -d "$W" ] && chmod -R u+w "$W" 2>/dev/null
rm -rf "$W" && mkdir -p "$W/out" "$W/tmp" "$W/cases" || exit 1
W="$(cd "$W" && pwd)" S="$(cd "$S" && pwd)" LIST="$(cd "$(dirname "$LIST")" && pwd)/$(basename "$LIST")"
cp -R "$S/$P" "$W/tree" || exit 1
T="$W/tree" KIND="$(cat "$T/kind")" DIR="$(cat "$T/dir")"
for fd in 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19; do eval "exec $fd>&-"; done
TMPDIR="$W/tmp" SHELL="$BASH" LC_ALL=C
export T TMPDIR SHELL LC_ALL
TIMEOUT="$(command -v timeout)"

one_automake() { # <test>
  cd "$T/b/$DIR" || return 99
  local f="$T/b/$DIR/$1" tst="$1"
  [ -e "$f" ] || f="$T/s/$DIR/$1"
  eval "$(sed "s|@T@|$T|g" "$T/te.sh")"
  if [ "$(head -c 4 "$f" | tail -c 3)" = ELF ]; then exec "$TIMEOUT" -k 10 "$LIMIT" "$f"; fi
  exec "$TIMEOUT" -k 10 "$LIMIT" "$BASH" "$f"
}

one_gawk() { # <test>
  cd "$T/b/test" || return 99
  rm -f "_$1"
  "$TIMEOUT" -k 10 "$LIMIT" make -s -o Makefile -o ../config.status VPATH="$T/s/test" srcdir="$T/s/test" \
    abs_srcdir="$T/s/test" top_srcdir="$T/s" abs_builddir="$T/b/test" abs_top_builddir="$T/b" "$1"
  local st=$?
  [ $st = 0 ] || return $st
  if [ -e "_$1" ]; then cat "_$1"; return 1; fi
  return 0
}

one_autotest() { # <number> <name>
  local d="$W/cases/$1" line
  mkdir -p "$d" && cd "$d" || return 99
  for f in atconfig atlocal; do sed "s|@T@|$T|g" "$T/b/tests/$f" > "$f" || return 99; done
  "$TIMEOUT" -k 10 "$LIMIT" "$BASH" "$T/s/tests/testsuite" "$1" > "$d/run.txt" 2>&1
  local st=$?
  cat "$d/run.txt"; cat testsuite.dir/*/testsuite.log 2>/dev/null
  [ $st = 124 ] || [ $st = 137 ] && return 124
  line="$(grep -E "^ *$1: " "$d/run.txt" | tail -1)"
  case $line in
    *' ok'|*'expected failure'*) return 0 ;;
    *skipped*) return 77 ;;
    '') return 99 ;;
  esac
  return 1
}

run_one() { # <list line>
  local t n st
  set -- $1
  case $KIND in
    autotest) n="$(printf '%03d' "$1")-$2" ;;
    *) n="${1#./}"; n="${n#tests/}"; n="${n//\//-}"; n="${n%.sh}" ;;
  esac
  # fd 9 is the tests' stderr, as automake's check opens it (init.sh's stderr_fileno_)
  ( one_$KIND "$@" ) < /dev/null > "$W/out/$n.log" 2>&1 9>&2
  st=$?
  echo "$st" > "$W/out/$n.exit"
  echo "ct: $n exit $st"
}

running=0
while read -r line; do
  case $line in ''|'#'*) continue ;; esac
  run_one "$line" &
  running=$((running + 1))
  if [ "$running" -ge "$J" ]; then wait -n; running=$((running - 1)); fi
done < "$LIST"
wait
echo "ct: done"
