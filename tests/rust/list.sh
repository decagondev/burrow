#!/bin/sh
# list.sh - what Rust does on Burrow (W54), run on the host and on Burrow
# with the same release and the same gcc (rustc, cargo and cc in PATH): each
# "rs: " line is compared (tests/go/compare.py -prefix rs), so none may name
# a path, a time or a number of CPUs. S01: rustc alone. S02: cargo.
# The overflow is in a thread: on musl Rust cannot name the main thread's.
# Everything is offline and under <work>, CARGO_HOME too.
#
# Usage: list.sh <tests/rust> <work-dir>
# Docs: docs/04-plan/waves/WAVE-54-rust.md.
set -eu
SRC=$1 W=$2
mkdir "$W"   # a fresh directory: fails if it is there
export CARGO_HOME="$W/cargo" CARGO_NET_OFFLINE=true CARGO_TERM_COLOR=never
say() { echo "rs: $*"; }

# --- S01: rustc
say "$(rustc --version)"
say "$(cargo --version)"
say "host $(rustc -vV | sed -n 's/^host: //p')"
cat > "$W/hello.rs" <<'E'
use std::collections::BTreeMap;
fn deep(n: u64) -> u64 { let a = [n; 64]; if n == u64::MAX { 0 } else { std::hint::black_box(&a); deep(n + 1) + a[0] } }
fn main() {
    let mut counts = BTreeMap::new();
    for w in "one two one three two one".split(' ') { *counts.entry(w).or_insert(0) += 1; }
    println!("hello {counts:?}");
    let sums: Vec<u64> = (0..4u64).map(|t| std::thread::spawn(move || (0..1000).map(|i| i * t).sum())).map(|h| h.join().unwrap()).collect();
    println!("threads {sums:?}");
    match std::env::args().nth(1).as_deref() {
        Some("panic") => panic!("on purpose"),
        Some("caught") => println!("caught {}", std::panic::catch_unwind(|| { let v: Vec<u8> = vec![]; v[std::hint::black_box(3)] }).is_err()),
        Some("overflow") => println!("{}", std::thread::spawn(|| deep(0)).join().unwrap()),
        _ => {}
    }
}
E
cd "$W"
rustc --edition 2024 -O -o hello hello.rs
./hello | sed 's/^/rs: /'
r=0; ./hello panic > /dev/null 2> err || r=$?; say "panic exit $r $(grep -c 'on purpose' err)"
./hello caught 2> /dev/null | sed -n 's/^caught/rs: caught/p'
r=0; ./hello overflow > /dev/null 2> err || r=$?; say "overflow exit $r $(grep -o 'has overflowed its stack' err | head -1)"
printf 'fn main() { let x: u32 = "no"; }' > bad.rs
r=0; rustc bad.rs 2> err || r=$?; say "bad exit $r $(grep -o 'error\[E[0-9]*\]' err | head -1)"
rustc --edition 2024 -C prefer-dynamic=no -C target-feature=-crt-static -o dyn hello.rs
say "dynamic $(./dyn | sed -n 1p)"
say "list done"
