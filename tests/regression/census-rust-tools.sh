#!/usr/bin/env bash
# census-rust-tools.sh - which system calls do Rust's tools make doing
# tests/rust's work (W54-S01)? Runs tests/rust/list.sh and cargo.sh on the host under
# strace -f with build/rust-root and Burrow's gcc (scripts/rust-host.sh) and
# compares the names with tests/regression/census-rust.txt, W44-S02's list:
# a new one fails until it is added there with its number, and implemented
# or its slice named (kernel/proc's TestCensusRust). Counts the release's
# programs and those they build, not the host's shell. Works in a new
# directory under /tmp, which it leaves.
#
# Usage: tests/regression/census-rust-tools.sh [build-dir]
# Docs: docs/04-plan/waves/WAVE-54-rust.md (S01).
set -euo pipefail
B="$(cd "${1:-build}" && pwd)"
EXPECT=tests/regression/census-rust.txt
command -v strace >/dev/null || { echo "RUST CENSUS FAIL: strace is not installed"; exit 1; }
[ -x "$B/rust-root/bin/cargo" ] || { echo "RUST CENSUS SKIP (make rust)"; exit 0; }
WORK="$(mktemp -d /tmp/burrow-rust-census.XXXXXX)"
scripts/rust-host.sh "$B" strace -f -qq -o "$B/census-rust-tools.strace" \
  sh -c 'sh tests/rust/list.sh "$1" "$2/list" && sh tests/rust/cargo.sh "$1" "$2/cargo"' lists "$PWD/tests/rust" "$WORK" > "$B/census-rust-tools.out" 2>&1 \
  || { echo "RUST CENSUS FAIL: tests/rust's lists failed on the host:"; tail -30 "$B/census-rust-tools.out"; exit 1; }
{ python3 tests/regression/census-own.py "$B/census-rust-tools.strace" "$B/rust-root/"
  python3 tests/regression/census-own.py "$B/census-rust-tools.strace" "$WORK/"; } | sort -u > "$B/census-rust-tools.seen"
grep -v '^#' "$EXPECT" | awk 'NF {print $1}' | sort -u > "$B/census-rust-tools.expected"
new=$(comm -23 "$B/census-rust-tools.seen" "$B/census-rust-tools.expected")
if [ -n "$new" ]; then
  echo "RUST CENSUS FAIL: new syscalls: $(echo $new)"
  echo "  add them to $EXPECT with their numbers (and implement them or name the slice)"
  exit 1
fi
echo "RUST CENSUS PASS ($(wc -l < "$B/census-rust-tools.seen") syscalls; kernel/proc's TestCensusRust checks each is served)"
