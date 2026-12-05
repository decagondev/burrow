#!/bin/sh
# rust.sh - W44-S02's Rust steps: cargo new makes a project and builds it,
# then the census crate (copied from tests/runtimes/rust/census, its one
# dependency vendored as a path crate) is built, run fetching <host:port>,
# and tested, all with --offline. cargo is first in PATH. Prints the
# program's lines and "rust: list done". Runs on the host for the census
# (tests/regression/census-runtimes.sh) and on Burrow from W47.
# Usage: rust.sh <tests/runtimes/rust> <work-dir> [host:port]
# Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S02).
set -e
src="$1"; work="$2"; addr="$3"
mkdir -p "$work"
cargo new -q --vcs none "$work/hello"
cargo run -q --offline --manifest-path "$work/hello/Cargo.toml" | sed 's/^/rust: new /'
cp -R "$src/census" "$work/census"
cargo build -q --offline --release --manifest-path "$work/census/Cargo.toml"
echo "rust: build ok"
"$work/census/target/release/census" $addr
cargo test -q --offline --workspace --manifest-path "$work/census/Cargo.toml" 2>&1 | grep -E '^test result' | sed 's/^/rust: /;s/ finished in .*//'
echo "rust: version $(rustc --version | cut -d' ' -f1-2)"
echo "rust: list done"
