#!/usr/bin/env bash
# git-suite.sh - the tree of git's own tests for Burrow (W34-S02): from
# git's build tree in the cache (make git built it, test helpers included,
# static for musl), the t/ directory with test-tool and test-fake-ssh, the
# test templates, and GIT-BUILD-OPTIONS with every path into the build tree
# made relative to $GIT_BUILD_DIR (test-lib.sh sources it after setting
# that) and no Perl on either side, so the same tree runs wherever it is: in the cache for the host's
# run (make git-host-tests) and at /mnt on Burrow from the ext2 GITSUITE
# disk (make git-tests). The tree lives in the cache, since git's t/ wants a
# case-sensitive file system (PIT-120). tests/git/run-t.sh and the list go
# beside it. Never writes outside <out-tree> and <out-img>.
# Docs: docs/04-plan/waves/WAVE-34-dev-tools.md.
#
# Usage: scripts/git-suite.sh <out-tree> <out-img> <size>
set -euo pipefail
OUT="$1" IMG="$2" SIZE="$3"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
G="${DEV_CACHE:-$HOME/.cache/burrow-dev}/build/git"
[ -x "$G/t/helper/test-tool" ] || { echo "git-suite: no $G/t/helper/test-tool (make git first)"; exit 1; }
rm -rf "$OUT" && mkdir -p "$OUT/t/helper" "$OUT/templates"
# t/ without the helpers' sources and objects or any trash left behind
(cd "$G" && tar cf - --exclude='t/helper' --exclude='trash directory.*' --exclude='t/test-results' t) | tar xf - -C "$OUT"
cp "$G/t/helper/test-tool" "$G/t/helper/test-fake-ssh" "$G/t/helper/test-sha1.sh" "$OUT/t/helper/"
cp -R "$G/templates/blt" "$OUT/templates/blt"
# PERL_PATH empty: Burrow has no Perl, so the host's run must not use its
# own either (test-lib's PERL_TEST_HELPERS and its perl() go by this path)
sed "s|'$G\\(/[^']*\\)\\{0,1\\}'|\"\$GIT_BUILD_DIR\\1\"|g; s|^PERL_PATH=.*|PERL_PATH=''|" "$G/GIT-BUILD-OPTIONS" > "$OUT/GIT-BUILD-OPTIONS"
if grep -q "$G" "$OUT/GIT-BUILD-OPTIONS"; then echo "git-suite: a build path is left in GIT-BUILD-OPTIONS"; exit 1; fi
cp "$ROOT/tests/git/run-t.sh" "$ROOT/tests/git/t-list.txt" "$OUT/"
python3 "$ROOT/scripts/mkext2.py" "$OUT" GITSUITE "$IMG" "$SIZE"
echo "git-suite: $(grep -v '^#' "$ROOT/tests/git/t-list.txt" | awk 'NF' | wc -l) files listed, $(du -sh "$OUT" | cut -f1) -> $IMG"
