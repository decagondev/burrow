#!/usr/bin/env bash
# gnu-suite.sh - the GNU packages' own tests for Burrow (W46-S04, S05): from
# coreutils' configured build tree in the cache (scripts/gnu.sh built it),
# its tests/, init.cfg, src/'s sources and its built programs (stripped,
# static like DEVDATA's), lib/config.h, and env.sh: the values
# TESTS_ENVIRONMENT gives each test, as the build's Makefile has them, with
# Perl, the compiler and make switched off and no French locale (musl has
# none). The test lists come from the same Makefile: list-user.txt (TESTS
# without the root-only tests and the Perl ones) and list-root.txt.
# tests/gnu/run-coreutils.sh and the launcher gnu-tests.sh go beside them,
# so the same tree runs from the cache for the host's run (make
# gnu-host-tests) and at /mnt on Burrow from the ext2 GNUSUITE disk (make
# gnu-tests). The other packages (findutils, grep, sed, gawk, diffutils,
# tar, gzip, patch) come from scripts/gnu-suite-pkg.sh beside it, run by
# tests/gnu/run-gnu.sh; packages.txt names them all.
# Never writes outside <out-tree> and <out-img>.
# Docs: docs/04-plan/waves/WAVE-46-bash-gnu.md (S04, S05).
#
# Usage: scripts/gnu-suite.sh <out-tree> <out-img> <size>
set -euo pipefail
OUT="$1" IMG="$2" SIZE="$3"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
C="${DEV_CACHE:-$HOME/.cache/burrow-dev}"
S="$C/src/coreutils-9.12" B="$C/build/gnu-coreutils"
STRIP="${STRIP:-$HOME/.cache/burrow-ports/cross/x86_64-linux-musl-cross/bin/x86_64-linux-musl-strip}"
[ -x "$B/src/ls" ] || { echo "gnu-suite: no $B/src/ls (make gnu first)"; exit 1; }

var() { make -s -C "$B" -f Makefile -f - print-var V="$1" <<'EOF'
print-var: ; @printf '%s\n' $($(V))
EOF
}

rm -rf "$OUT" && mkdir -p "$OUT/coreutils/src" "$OUT/coreutils/lib"
D="$OUT/coreutils"
(cd "$S" && tar cf - tests init.cfg) | tar xf - -C "$D"
cp "$S"/src/*.c "$S"/src/*.h "$D/src/"
# factor's tests t00..t40 are made by make from tests/factor/create-test.sh
gen="$(var TESTS | grep '^tests/factor/t[0-9]*\.sh$')"
make -s -C "$B" $gen >/dev/null
for t in $gen; do cp "$B/$t" "$D/$t"; done
cp "$B/lib/config.h" "$D/lib/"
progs="$(var built_programs) getlimits"
for p in $progs; do
  f="$B/src/$p"
  file "$f" | grep -q 'static' || { echo "gnu-suite: $f is not static"; exit 1; }
  "$STRIP" -o "$D/src/$p" "$f"
done
# install is built as ginstall; the tests call both
ln -sf ginstall "$D/src/install"
cat > "$D/env.sh" <<EOF
# TESTS_ENVIRONMENT's values for coreutils $(var VERSION) (scripts/gnu-suite.sh)
export VERSION='$(var VERSION)' PACKAGE_VERSION='$(var PACKAGE_VERSION)' LOCALE_FR=none LOCALE_FR_UTF8=none
export built_programs='$(var built_programs | tr '\n' ' ')'
export host_os='$(var host_os)' srcdir=. top_srcdir=. EXEEXT=
export CC=false MAKE=false PERL=false AWK=gawk EGREP='grep -E'
EOF
root="$(var all_root_tests | grep '\.sh$' | sort)"
printf '%s\n' "$root" > "$D/list-root.txt"
var TESTS | grep '\.sh$' | sort | grep -vxF -f "$D/list-root.txt" > "$D/list-user.txt"
PKGS="coreutils findutils grep sed gawk diffutils tar gzip patch"
for p in $PKGS; do [ $p = coreutils ] || bash "$ROOT/scripts/gnu-suite-pkg.sh" "$OUT" $p; done
echo "$PKGS" > "$OUT/packages.txt"
cp "$ROOT/tests/gnu/run-coreutils.sh" "$ROOT/tests/gnu/run-gnu.sh" "$ROOT/tests/gnu/smoke-suite.sh" "$ROOT/tests/gnu/smoke-list.txt" "$OUT/"
# what Burrow's keys type: one short line, since a long one is often garbled
cat > "$OUT/gnu-tests.sh" <<'EOS'
# sh /mnt/gnu-tests.sh root|user [pkg...]: the packages' tests on Burrow, four
# at a time, every package of packages.txt with a list for root|user unless
# named; each work tree is removed after its run, its out/ kept
export PATH=/opt/dev/bin:/opt/gcc/bin:/bin:/sbin:/usr/bin:/usr/sbin
who=$1; shift; [ $# = 0 ] && set -- $(cat /gnu-pkgs.txt 2>/dev/null || cat /mnt/packages.txt)
# root's tests run in /ct: the tests switch to nobody, who must reach the files
W=~/ct; [ "$who" = root ] && W=/ct
for p; do
  [ -s /mnt/$p/list-$who.txt ] || continue
  # tar's sparse05 writes 10 GB: on the 1 GiB root it fills the disk under the
  # tests beside it (named in skips-tar.txt)
  grep -v '^173 sparse05$' /mnt/$p/list-$who.txt > ~/list-$p.txt
  bash /mnt/run-gnu.sh /mnt $p ~/list-$p.txt $W/$p 4 600 2>&1 | tee ~/gnu-tests-$p.log
  chmod -R u+w $W/$p/tree; rm -rf $W/$p/tree
  echo "gnu-tests: $who $p $(grep -c ' exit 0$' ~/gnu-tests-$p.log) passed of $(grep -c '^ct: .* exit' ~/gnu-tests-$p.log), $(tail -1 ~/gnu-tests-$p.log)"
done
echo "gnu-tests: $who all done"
EOS
python3 "$ROOT/scripts/mkext2.py" --keep-modes "$OUT" GNUSUITE "$IMG" "$SIZE"
echo "gnu-suite: coreutils $(wc -l < "$D/list-user.txt") tests as a user, $(wc -l < "$D/list-root.txt") as root," \
  "$(var TESTS | grep -c '\.x\?pl$') Perl tests left out, $(du -sh "$OUT" | cut -f1) -> $IMG"
