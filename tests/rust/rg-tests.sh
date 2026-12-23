#!/bin/sh
# rg-tests.sh - ripgrep's own tests, every crate of its workspace (W54-S05),
# run on the host and on Burrow with the same Rust and the same gcc. Prints
# one "rt: <suite> | <test> | <result>" line a test, sorted, which
# tests/go/compare.py -prefix rt compares; the tests skips.txt names are run
# on neither. The time, which differs, is on a line of its own; a failing
# test's own output follows as "failed: " lines (libtest's word for one is
# written "not ok": a smoke stops at it). <src> is ripgrep.sh's.
#
# Usage: rg-tests.sh <tests/rust> <src> <work-dir>
# Docs: docs/04-plan/waves/WAVE-54-rust.md (S05).
set -eu
T=$1 SRC=$2 W=$3
mkdir "$W"   # a fresh directory: fails if it is there
cp -R "$SRC/ripgrep" "$W/ripgrep"
mkdir "$W/home"
printf '[source.crates-io]\nreplace-with = "vendored"\n[source.vendored]\ndirectory = "%s"\n' "$SRC/vendor" > "$W/home/config.toml"
cd "$W/ripgrep"
export CARGO_HOME="$W/home" CARGO_TERM_COLOR=never CARGO_TERM_PROGRESS_WHEN=never
# Set at all, RUSTFLAGS replaces ripgrep's own .cargo/config.toml, whose
# +crt-static leaves a musl host no procedural macros (a dev-dependency has one).
export RUSTFLAGS="-C debuginfo=1"

s=$(date +%s)
cargo test --workspace --frozen --no-run > "$W/build.log" 2>&1 || { tail -40 "$W/build.log"; exit 1; }
echo "ripgrep's tests: built in $(($(date +%s) - s)) s"

set --
while read -r name why; do
  case "$name" in ''|'#'*) ;; *) set -- "$@" --skip "$name"; echo "rt: skipped $name" ;; esac
done < "$T/skips.txt"
s=$(date +%s) r=0
cargo test --workspace --frozen --no-fail-fast -- "$@" > "$W/tests.log" 2>&1 || r=$?
echo "ripgrep's tests: ran in $(($(date +%s) - s)) s"
awk '/^ +Running /   { suite = $NF; sub(/^.*\//, "", suite); sub(/-[0-9a-f]+\)$/, "", suite) }
     /^ +Doc-tests / { suite = "doc " $2 }
     /^test .* \.\.\. / { line = $0; sub(/^test /, "", line); sub(/ \.\.\. /, " | ", line); print "rt: " suite " | " line }' \
  "$W/tests.log" | sed 's/FAILED/not ok/' | sort > "$W/results"
cat "$W/results"
sed -n '/^failures:$/,/^test result/{s/FAILED/not ok/g;s/^/failed: /p;}' "$W/tests.log"
echo "rt: $(grep -c '| ok$' "$W/results") passed, exit $r"
echo "rt: tests done"
