#!/usr/bin/env bash
# rust-host.sh - run a command on the host with Burrow's Rust (W54-S01):
# build/rust-root's rustc and cargo first in PATH, and cc a link to
# build/gcc-root's gcc (made in build/rust-host-bin), the very program
# Burrow links with, so a build here is the reference for the same build
# there. The release's programs run through the host's musl loader with
# GCCDATA's libgcc_s. The caller's make flags stop here: a build script that
# runs make hands them on with its own in front, and -k became a target
# (BUG-0277).
# Docs: docs/04-plan/waves/WAVE-54-rust.md.
#
# Usage: scripts/rust-host.sh <build-dir> <command> [argument]...
set -euo pipefail
B="$(cd "$1" && pwd)"; shift
G="$(readlink -f "$B/gcc-root")"
[ -e /lib/ld-musl-x86_64.so.1 ] || { echo "rust-host: no musl loader on the host (musl-tools)"; exit 1; }
unset MAKEFLAGS MFLAGS MAKELEVEL
mkdir -p "$B/rust-host-bin"
ln -sfn "$G/bin/gcc" "$B/rust-host-bin/cc"
PATH="$B/rust-host-bin:$B/rust-root/bin:$PATH:$G/bin" LD_LIBRARY_PATH="$G/lib64" exec "$@"
