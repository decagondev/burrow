#!/usr/bin/env bash
# bash-suite.sh - the tree of bash's own tests for Burrow (W46-S02): from
# bash's build tree in the cache (make bash built it), the tests/ directory
# and the helpers bash's `make tests` builds (recho, zecho, printenv, xcase,
# static for musl like bash), with tests/bash/run-tests.sh beside them, so
# the same tree runs in the cache for the host's run (make bash-host-tests)
# and at /mnt on Burrow from the ext2 BASHSUITE disk (make bash-tests). The
# loadable builtins are left out: a static bash cannot load them on either
# side. Never writes outside <out-tree> and <out-img>.
# Docs: docs/04-plan/waves/WAVE-46-bash-gnu.md (S02).
#
# Usage: scripts/bash-suite.sh <out-tree> <out-img> <size>
set -euo pipefail
OUT="$1" IMG="$2" SIZE="$3"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
B="${DEV_CACHE:-$HOME/.cache/burrow-dev}/build/bash/bash-5.3"
[ -x "$B/bash" ] || { echo "bash-suite: no $B/bash (make bash first)"; exit 1; }
(cd "$B" && make -s recho zecho printenv xcase >/dev/null)
for h in recho zecho printenv xcase; do
  file "$B/$h" | grep -q 'statically linked' || { echo "bash-suite: $B/$h is not static"; exit 1; }
done
rm -rf "$OUT" && mkdir -p "$OUT/helpers"
(cd "$B" && tar cf - --exclude='*.orig' --exclude='*~' tests) | tar xf - -C "$OUT"
cp "$B/recho" "$B/zecho" "$B/printenv" "$B/xcase" "$OUT/helpers/"
cp "$ROOT/tests/bash/run-tests.sh" "$OUT/"
# what Burrow's keys type: one short line, since a long one is often garbled
cat > "$OUT/bash-tests.sh" <<'EOS'
BASH_TESTS_PROGRESS=/dev/tty sh /mnt/run-tests.sh /mnt/tests /mnt/helpers /bin/bash ~/bt 300 > ~/bash-tests.log 2>&1
tail -1 ~/bash-tests.log | sed 's/^bt:/bash-tests:/'
EOS
python3 "$ROOT/scripts/mkext2.py" --keep-modes "$OUT" BASHSUITE "$IMG" "$SIZE"
echo "bash-suite: $(ls "$OUT"/tests/run-* | wc -l) scripts, $(du -sh "$OUT" | cut -f1) -> $IMG"
