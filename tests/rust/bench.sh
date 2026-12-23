#!/bin/sh
# bench.sh - Rust build times (W54-S06, make rust-bench): rustc's own start,
# a hello world built cold and after a change, ripgrep's release build cold
# and with nothing to do, and the rg it made searching its vendored crates.
# The same script on the host (scripts/rust-host.sh, on four CPUs) and on
# Burrow; each result is a "bench: <name> <milliseconds>" line, read by
# tests/smoke/rust-budgets.py. Fetches nothing.
#
# Usage: bench.sh <src> <work-dir>   (<src>: ripgrep.sh's)
# Docs: docs/04-plan/waves/WAVE-54-rust.md (S06).
set -eu
SRC=$1 W=$2
mkdir "$W"   # a fresh directory: fails if it is there
mkdir "$W/home"
printf '[source.crates-io]\nreplace-with = "vendored"\n[source.vendored]\ndirectory = "%s"\n' "$SRC/vendor" > "$W/home/config.toml"
export CARGO_HOME="$W/home" CARGO_TERM_COLOR=never CARGO_TERM_PROGRESS_WHEN=never
ms() { awk '{ printf "%d\n", $1 * 1000 }' /proc/uptime; }   # busybox date has no %N

# timed <name> <command...>: one "bench:" line, the command's output to a log.
timed() {
  name="$1"; shift
  t0=$(ms)
  "$@" > "$W/$name.log" 2>&1 || { tail -20 "$W/$name.log"; echo "bench: $name failed"; exit 1; }
  echo "bench: $name $(($(ms) - t0))"
}
starts() { for _ in 1 2 3 4 5; do rustc --version; done; }

rustc --version > /dev/null   # the compiler's library, read once
timed rustc-5 starts
cargo new -q --vcs none "$W/hello"
cd "$W/hello"
timed hello-cold cargo build --offline
echo 'pub fn more() {}' >> src/main.rs
timed hello-changed cargo build --offline
cp -R "$SRC/ripgrep" "$W/ripgrep"
cd "$W/ripgrep"
export RUSTFLAGS="-C debuginfo=1"   # set at all, it replaces ripgrep's own (rg-tests.sh)
timed ripgrep-cold cargo build --release --frozen
timed ripgrep-warm cargo build --release --frozen
target/release/rg -c '\bunsafe\b' "$SRC/vendor" > /dev/null  # every file read once: the host has them in memory
timed search target/release/rg -c '\bunsafe\b' "$SRC/vendor"
echo "bench: do""ne"
