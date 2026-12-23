#!/bin/sh
# ripgrep.sh - ripgrep built from source (W54-S04), run on the host and on
# Burrow with the same Rust and the same gcc: "rg: " lines compared
# (tests/go/compare.py -prefix rg), the binary's sha256 among them. <src>
# holds ripgrep/ (scripts/rust-tools.sh's pin) and vendor/ (its crates,
# scripts/rust-crates.py): the RUSTSRC disk on Burrow. Its allocator,
# jemalloc, is C: configured with sh, built with make and gcc. No path may
# reach the binary, so both compilers write /src and /vendor for the two
# folders, and gcc /gcc for its own. The lines may name no path and no time;
# the time is on a line of its own.
#
# Usage: ripgrep.sh <src> <work-dir>
# Docs: docs/04-plan/waves/WAVE-54-rust.md (S04).
set -eu
SRC=$1 W=$2
mkdir "$W"   # a fresh directory: fails if it is there
say() { echo "rg: $*"; }
cp -R "$SRC/ripgrep" "$W/ripgrep"
mkdir "$W/home"
printf '[source.crates-io]\nreplace-with = "vendored"\n[source.vendored]\ndirectory = "%s"\n' "$SRC/vendor" > "$W/home/config.toml"
cd "$W/ripgrep"
export CARGO_HOME="$W/home" CARGO_TERM_COLOR=never CARGO_TERM_PROGRESS_WHEN=never
# gcc for musl reads musl's stddef.h before its own where it was installed
# (/opt/gcc), and its own first where it was moved to (the host's copy);
# jemalloc's debug data names the one read. -isystem puts gcc's first on both.
INC=$(cd "$(cc -print-file-name=include)" && pwd -P)
GCC=${INC%/lib/gcc/*}
export CFLAGS="-isystem $INC -ffile-prefix-map=$W/ripgrep=/src -ffile-prefix-map=$SRC/vendor=/vendor -ffile-prefix-map=$GCC=/gcc"
export RUSTFLAGS="--remap-path-prefix=$W/ripgrep=/src --remap-path-prefix=$SRC/vendor=/vendor"

s=$(date +%s)
cargo build --release --frozen > "$W/build.log" 2>&1 || { tail -40 "$W/build.log"; exit 1; }
echo "ripgrep: built cold in $(($(date +%s) - s)) s"
say "compiled $(grep -c '^ *Compiling' "$W/build.log") crates"
s=$(date +%s)
cargo build --release --frozen > "$W/again.log" 2>&1
echo "ripgrep: built again in $(($(date +%s) - s)) s"
say "again $(grep -c '^ *Compiling' "$W/again.log" || true)"
rg=target/release/rg
say "sha256 $(sha256sum $rg | cut -d' ' -f1)"
say "size $(wc -c < $rg | tr -d ' ')"
say "$($rg --version | sed -n 1p)"
say "matches $($rg -c 'fn ' crates | sort | sed 's/^/ /' | tr -d '\n' | sha256sum | cut -c1-16)"
say "words $($rg -oIN '\bunsafe\b' "$SRC/vendor" | wc -l | tr -d ' ')"
say "json $($rg --json 'struct Searcher' crates/searcher | grep -c '"type":"match"')"
r=0; $rg 'no such text at all' crates > /dev/null || r=$?; say "nothing found: exit $r"
say "ripgrep done"
