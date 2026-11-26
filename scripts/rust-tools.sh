#!/usr/bin/env bash
# rust-tools.sh - fetch, verify and build ripgrep and fd for Burrow (W34-S06):
# Rust programs, cross-built on the host by rustup's stable toolchain for
# x86_64-unknown-linux-musl (static; there is no Rust on Burrow). Install the
# toolchain once with rustup (`rustup target add x86_64-unknown-linux-musl`).
# Each source tarball is pinned by sha256; their crates come from crates.io
# through cargo with --locked, each checked against the project's Cargo.lock.
# fd is built without its jemalloc feature (musl's malloc; no C build).
# Adds bin/rg and bin/fd to the DEVDATA tree (<out>, mounted at /opt/dev).
# Run after scripts/git.sh, which empties <out>/bin. Never installs anything
# outside <out>, the cache and cargo's own registry.
# Docs: docs/04-plan/waves/WAVE-34-dev-tools.md (S06), PORTING.md.
#
# Usage: scripts/rust-tools.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: rust-tools.sh <out-dir>}" && cd "$1" && pwd)"
CACHE="${DEV_CACHE:-$HOME/.cache/burrow-dev}"
CARGO="${CARGO:-$HOME/.cargo/bin/cargo}"
TARGET=x86_64-unknown-linux-musl
RG=16.0.0
RG_SHA256=17e7a1a0db80ed9618a0963c7ae4aecb8fce25c70cf7ebed514daf2b38a0d153
FD=10.5.2
FD_SHA256=8991b6504cac33c00528050622dfe3f2a0db1be1a6faf99f69b46d1a8f737dc5

[ -x "$CARGO" ] || { echo "rust-tools: no cargo (install rustup, then: rustup target add $TARGET)"; exit 1; }
"${CARGO%/cargo}/rustup" target list --installed 2> /dev/null | grep -qx $TARGET ||
  { echo "rust-tools: no $TARGET target (rustup target add $TARGET)"; exit 1; }

fetch() { # url file sha256 dir-it-makes
  if [ ! -f "$CACHE/dl/$2" ]; then
    mkdir -p "$CACHE/dl"
    echo "rust-tools: downloading $1"
    curl -fsSL -o "$CACHE/dl/$2.part" "$1"
    mv "$CACHE/dl/$2.part" "$CACHE/dl/$2"
  fi
  echo "$3  $CACHE/dl/$2" | sha256sum -c --quiet - || { echo "rust-tools: $2 does not match the pinned sha256"; exit 1; }
  [ -d "$CACHE/src/$4" ] || { mkdir -p "$CACHE/src" && tar -xzf "$CACHE/dl/$2" -C "$CACHE/src" --no-same-owner; }
}
# build <name> <src-dir> <binary> [cargo arguments...]
build() {
  local name=$1 src=$2 bin=$3
  shift 3
  local log="$CACHE/build/$name.log"
  mkdir -p "$CACHE/build" "$OUT/bin"
  (cd "$CACHE/src/$src" && CARGO_TARGET_DIR="$CACHE/build/$name-target" \
    "$CARGO" build --release --locked --target $TARGET "$@" > "$log" 2>&1) ||
    { echo "rust-tools: $name failed; the end of $log:"; tail -30 "$log"; exit 1; }
  cp "$CACHE/build/$name-target/$TARGET/release/$bin" "$OUT/bin/$bin"
  strip "$OUT/bin/$bin"
}
fetch "https://github.com/BurntSushi/ripgrep/archive/refs/tags/$RG.tar.gz" "ripgrep-$RG.tar.gz" "$RG_SHA256" "ripgrep-$RG"
fetch "https://github.com/sharkdp/fd/archive/refs/tags/v$FD.tar.gz" "fd-$FD.tar.gz" "$FD_SHA256" "fd-$FD"
build ripgrep "ripgrep-$RG" rg
build fd "fd-$FD" fd --no-default-features --features completions
echo "rust-tools: ripgrep $RG and fd $FD (static for musl) -> $OUT/bin/rg, $OUT/bin/fd"
