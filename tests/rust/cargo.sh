#!/bin/sh
# cargo.sh - what cargo does on Burrow (W54-S02), run after list.sh on the
# host and on Burrow: "rs: " lines compared as list.sh's, so none may name a
# path, a time or a number of CPUs. A new project; tests that pass, fail and
# come from the documentation; check, clippy and rustfmt; a workspace
# (tests/rust/ws: a library with a build script that compiles C with cc, and
# a program that uses it); a rebuild with nothing to do, and one after a
# change, which must compile only what changed.
#
# Usage: cargo.sh <tests/rust> <work-dir>
# Docs: docs/04-plan/waves/WAVE-54-rust.md (S02).
set -eu
SRC=$1 W=$2
mkdir "$W"   # a fresh directory: fails if it is there
export CARGO_HOME="$W/cargo" CARGO_NET_OFFLINE=true CARGO_TERM_COLOR=never CARGO_TERM_PROGRESS_WHEN=never
say() { echo "rs: $*"; }
# units <file>: the crates a build compiled, sorted.
units() { sed -n 's/^ *Compiling \([^ ]*\) .*/\1/p' "$1" | sort | tr '\n' ' '; }

cd "$W"
cargo new -q --vcs none hello
cd hello
say "new $(cargo run -q)"
cat > src/lib.rs <<'E'
//! A library to test.

/// Adds one.
///
/// ```
/// assert_eq!(hello::next(1), 2);
/// ```
pub fn next(n: u32) -> u32 {
    n + 1
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn passes() {
        assert_eq!(next(41), 42);
    }

    #[test]
    #[should_panic(expected = "overflow")]
    fn panics() {
        next(std::hint::black_box(u32::MAX));
    }

    #[test]
    #[ignore]
    fn fails() {
        assert_eq!(next(1), 3, "on purpose");
    }
}
E
cargo test -q > out 2>&1 || { cat out; exit 1; }
grep '^test result' out | sed 's/; finished in.*//;s/^/rs: /'
r=0; cargo test -q -- --ignored > out 2>&1 || r=$?
say "failing test exit $r $(grep -c 'on purpose' out)"
cargo check -q && say "check ok"
cargo fmt --check && say "fmt ok"
cargo clippy -q -- -D warnings && say "clippy ok"
echo 'pub fn same(x: bool) -> bool { return x == true; }' >> src/lib.rs
r=0; cargo clippy -q -- -D warnings > out 2>&1 || r=$?
say "clippy finds exit $r $(grep -o 'clippy::[a-z_]*' out | sort -u | tr '\n' ' ')"
r=0; cargo fmt --check > out 2>&1 || r=$?; say "fmt finds exit $r"

cp -R "$SRC/ws" "$W/ws"
cd "$W/ws"
cargo build --release > out 2>&1 || { cat out; exit 1; }
say "workspace built $(units out)"
say "$(./target/release/app 7)"
cargo build --release > out 2>&1; say "again compiled: $(units out)"
sleep 1   # a later date than the build's, on any file system
echo '// changed' >> app/src/main.rs
cargo build --release > out 2>&1; say "after a change in app: $(units out)"
sleep 1
echo '/* changed */' >> clib/c/mix.c
cargo build --release > out 2>&1; say "after a change in C: $(units out)"
cargo test -q --workspace > out 2>&1 || { cat out; exit 1; }
say "workspace tests $(grep -c '^test result: ok' out)"
cargo run -q --release -p app -- 9 | sed 's/^/rs: /'
cargo tree --workspace --prefix depth | sed 's/ (.*//;s/^/rs: tree /'
cargo clean -q && say "clean $([ -d target ] && echo left || echo gone)"
say "cargo done"
