#!/usr/bin/env bash
# rust.sh - the RUSTDATA disk's tree (W54-S01): W44-S02's pinned official
# Rust release for x86_64-unknown-linux-musl (scripts/runtimes.sh, make
# runtimes first), copied into <out>, mounted at /opt/rust. Its programs are
# dynamic on musl's loader; libgcc_s comes from GCCDATA. Left out: LLVM's
# own tools (700 MB; rust-lld, gcc-ld and rust-objcopy stay, since rustc
# and cargo run them), the analysis files, the manual pages, gdb's and
# lldb's wrappers. Added: rust.env and bin/cc, a link to GCCDATA's gcc,
# since rustc links by running cc. Copies over what an earlier run left: for
# another release start from an empty <out>. Never writes outside <out>.
# Docs: docs/04-plan/waves/WAVE-54-rust.md (S01).
#
# Usage: scripts/rust.sh <runtimes-root> <out-dir>
set -euo pipefail
SRC="$(readlink -f "${1:?usage: rust.sh <runtimes-root> <out-dir>}")/rust"
OUT="$(mkdir -p "${2:?usage: rust.sh <runtimes-root> <out-dir>}" && cd "$2" && pwd)"
HERE="$(cd "$(dirname "$0")/.." && pwd)"
T=x86_64-unknown-linux-musl
[ -x "$SRC/bin/cargo" ] || { echo "rust: no Rust in $1 (make runtimes fetches it)"; exit 1; }
mkdir -p "$OUT/bin" "$OUT/lib/rustlib/$T/bin"
for f in "$SRC"/bin/*; do
  case "${f##*/}" in rust-gdb*|rust-lldb) ;; *) cp -a "$f" "$OUT/bin/" ;; esac
done
cp -a "$SRC/libexec" "$OUT/"
cp -a "$SRC"/lib/librustc_driver-*.so "$OUT/lib/"
cp -a "$SRC/lib/rustlib/etc" "$OUT/lib/rustlib/"
cp -a "$SRC/lib/rustlib/$T/lib" "$OUT/lib/rustlib/$T/"
for t in rust-lld gcc-ld rust-objcopy; do cp -a "$SRC/lib/rustlib/$T/bin/$t" "$OUT/lib/rustlib/$T/bin/"; done
ln -sfn /opt/gcc/bin/gcc "$OUT/bin/cc"
cp "$HERE/user/rust-env/rust.env" "$OUT/rust.env"
n=$(find "$OUT/lib" -maxdepth 1 -name 'librustc_driver-*.so' | wc -l)
[ "$n" = 1 ] || { echo "rust: $n releases in $OUT; start from an empty directory"; exit 1; }
touch "$OUT/bin/cargo"   # make's target: newer than its inputs (cp -a keeps dates)
echo "rust: the release in $OUT ($(du -sm "$OUT" | cut -f1) MiB)"
