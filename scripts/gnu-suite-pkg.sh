#!/usr/bin/env bash
# gnu-suite-pkg.sh - one GNU package's own tests for Burrow (W46-S05), for
# scripts/gnu-suite.sh: from the package's configured build tree in the
# cache (scripts/gnu.sh built it) into <out>/<pkg>: s/ (the source tree),
# b/ (the build tree without objects, its programs stripped and static, its
# test helpers built), kind (automake, gawk or autotest), dir (where the
# tests run, below b/), list-user.txt and, for automake packages, te.sh:
# the TESTS_ENVIRONMENT make check gives each test, its paths written as
# @T@/s and @T@/b (the runner's tree), srcdir exported as automake's
# check does, with the compiler, make and Perl switched off. gawk's
# tests are make targets (its test/Makefile; Burrow's make is GCCDATA's),
# tar's are autotest's numbered cases. Lists leave out Perl's tests and
# gnulib's own unit tests (gnulib-tests/, as coreutils' run does), and
# findutils' DejaGnu suites (no runtest on either side).
# tests/gnu/run-gnu.sh runs them. Never writes outside <out>/<pkg>.
# Docs: docs/04-plan/waves/WAVE-46-bash-gnu.md (S05).
#
# Usage: scripts/gnu-suite-pkg.sh <out> <pkg>
set -euo pipefail
OUT="$1" P="$2"
C="${DEV_CACHE:-$HOME/.cache/burrow-dev}"
STRIP="${STRIP:-$HOME/.cache/burrow-ports/cross/x86_64-linux-musl-cross/bin/x86_64-linux-musl-strip}"
B="$C/build/gnu-$P"
S="$(ls -d "$C/src/$P"-[0-9]* | head -1)"
[ -f "$B/Makefile" ] || { echo "gnu-suite: no $B (make gnu first)"; exit 1; }

# var <dir> <variable>: one word a line, as make has it
var() { make -s -C "$1" -f Makefile -f - print-var V="$2" <<'EOF'
print-var: ; @printf '%s\n' $($(V))
EOF
}

case $P in
  findutils|sed) kind=automake dir=. ;;
  grep|diffutils|gzip|patch) kind=automake dir=tests ;;
  gawk) kind=gawk dir=test ;;
  tar) kind=autotest dir=tests ;;
  *) echo "gnu-suite: no recipe for $P"; exit 1 ;;
esac

# the test helpers make check builds first
case $kind in
  automake|autotest) h="$(var "$B/$dir" check_PROGRAMS | grep -v '^gnulib-tests/' || true)"
    # findutils' tests look only in the source's gl/lib, not the build's
    # (where configure made error.h for musl)
    inc=; [ $P = findutils ] && inc="AM_CPPFLAGS=-I$S/gl/lib -I$B/gl/lib"
    [ -z "$h" ] || make -s -C "$B/$dir" ${inc:+"$inc"} $h >/dev/null ;;
esac

D="$OUT/$P"
rm -rf "$D" && mkdir -p "$D/s" "$D/b"
(cd "$S" && tar cf - --exclude=.git .) | tar xf - -C "$D/s"
(cd "$B" && tar cf - --exclude='*.o' --exclude='*.a' --exclude=.deps --exclude=gnulib-tests .) | tar xf - -C "$D/b"
# every ELF program static and stripped, as DEVDATA's are
find "$D/b" -type f -perm -u+x | while read -r f; do
  file "$f" | grep -q ELF || continue
  file "$f" | grep -q 'static' || { echo "gnu-suite: $f is not static"; exit 1; }
  "$STRIP" "$f"
done
echo "$kind" > "$D/kind"
echo "$dir" > "$D/dir"

# host paths written as @T@/s and @T@/b, the runner's tree
paths() { sed -e "s|$B|@T@/b|g" -e "s|$S|@T@/s|g"; }

case $kind in
automake)
  make -s -C "$B/$dir" -f Makefile -f - print-te OUTF="$D/te.sh" <<'EOF'
print-te: ; $(file >$(OUTF),$(TESTS_ENVIRONMENT))
EOF
  { echo "srcdir=@T@/s/$dir; export srcdir;"; paths < "$D/te.sh"; } > "$D/te.sh.new" && mv "$D/te.sh.new" "$D/te.sh"
  # a list make works out at check time (diffutils' `...`) is worked out
  # here, where make and the build's Makefiles are
  python3 "$(dirname "$0")/gnu-suite-te.py" "$D/te.sh" "$B/$dir"
  printf '\nexport CC=false MAKE=false PERL=false\n' >> "$D/te.sh"
  var "$B/$dir" TESTS | grep -v '\.pl$' | sort > "$D/list-user.txt" ;;
gawk)
  for v in BASIC_TESTS UNIX_TESTS GAWK_EXT_TESTS ARRAYDEBUG_TESTS LOCALE_CHARSET_TESTS MACHINE_TESTS; do
    var "$B/test" $v
  done | sort -u > "$D/list-user.txt" ;;
autotest)
  for f in atconfig atlocal; do paths < "$B/tests/$f" > "$D/b/tests/$f"; done
  # "N name" a case, from the suite's own list
  bash "$S/tests/testsuite" --list | awk '$1 ~ /^[0-9]+:$/ { sub(":", "", $1); sub(/.at:.*/, "", $2); print $1, $2 }' > "$D/list-user.txt" ;;
esac
: > "$D/list-root.txt"
echo "gnu-suite: $P ($kind) $(grep -c . "$D/list-user.txt") tests, $(du -sh "$D" | cut -f1)"
