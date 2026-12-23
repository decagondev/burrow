#!/bin/sh
# crates.sh - crates from a registry (W54-S03), run after cargo.sh on the
# host and on Burrow: "rs: " lines compared as list.sh's. tests/rust/crates
# (serde with its derive macro, serde_json, rayon) is fetched and built from
# the registry named, which stands in for crates.io; then `cargo vendor`
# writes its crates to a folder and it builds from that with no network. Two
# projects built at once share one empty CARGO_HOME (cargo's own locks). A
# crate whose bytes are not its checksum's is refused.
#
# Usage: crates.sh <tests/rust> <work-dir> <registry-url>
#   <registry-url>  tests/smoke/crate-registry.py's, http://<host>:<port>
# Docs: docs/04-plan/waves/WAVE-54-rust.md (S03).
set -eu
SRC=$1 W=$2 URL=$3
mkdir "$W"   # a fresh directory: fails if it is there
export CARGO_TERM_COLOR=never CARGO_TERM_PROGRESS_WHEN=never
say() { echo "rs: $*"; }
# home <name> <index-url>: a new CARGO_HOME whose crates.io is that index.
home() {
  mkdir "$W/$1"
  printf '[source.crates-io]\nreplace-with = "mirror"\n[source.mirror]\nregistry = "sparse+%s/"\n' "$2" > "$W/$1/config.toml"
}
run() { "$1/target/debug/crates" | sed 's/^/rs: /'; }

home home "$URL/index"
cp -R "$SRC/crates" "$W/one"
cd "$W/one"
export CARGO_HOME="$W/home"
cargo fetch --locked > out 2>&1 || { cat out; exit 1; }
say "fetched $(ls "$CARGO_HOME"/registry/cache/*/ | wc -l | tr -d ' ') crates"
cargo build --frozen > out 2>&1 || { cat out; exit 1; }
run .
cargo tree --frozen --prefix depth | sed 's/ (.*//;s/^/rs: tree /'

cargo vendor --respect-source-config --locked "$W/vendor" > "$W/vendor.toml" 2> out || { cat out; exit 1; }
say "vendored $(ls "$W/vendor" | wc -l | tr -d ' ')"
mkdir "$W/home2"
printf '[source.crates-io]\nreplace-with = "vendored"\n[source.vendored]\ndirectory = "%s"\n' "$W/vendor" > "$W/home2/config.toml"
cp -R "$SRC/crates" "$W/two"
cd "$W/two"
CARGO_HOME="$W/home2" cargo test --frozen -q > out 2>&1 || { cat out; exit 1; }
say "from the vendored folder: $(grep -c '^test result: ok. 1 passed' out) passed"

home shared "$URL/index"
cp -R "$SRC/crates" "$W/three"
cp -R "$SRC/crates" "$W/four"
export CARGO_HOME="$W/shared"
(cd "$W/three" && cargo build --locked > out 2>&1) & a=$!
(cd "$W/four" && cargo build --locked > out 2>&1) & b=$!
r=0; wait $a || r=$?; wait $b || r=$?
[ $r = 0 ] || { cat "$W/three/out" "$W/four/out"; exit 1; }
[ "$(run "$W/three")" = "$(run "$W/four")" ] && say "two builds at once agree"

home bad "$URL/bad/index"
cp -R "$SRC/crates" "$W/five"
cd "$W/five"
r=0; CARGO_HOME="$W/bad" cargo fetch --locked > out 2>&1 || r=$?
say "a changed crate: exit $r $(grep -o 'failed to verify the checksum' out | sort -u)"
say "crates done"
