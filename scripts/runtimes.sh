#!/usr/bin/env bash
# runtimes.sh - the managed runtimes and Rust, unpacked for W44's censuses
# (W44-S02): Temurin JDK 25 built for musl (Alpine), the .NET 10 SDK for
# linux-musl-x64 and Rust stable's x86_64-unknown-linux-musl host tools,
# each downloaded once into $RUNTIMES_CACHE/dl and checked against the
# pinned hash (Adoptium's API, the .NET release metadata's sha512, Rust's
# .sha256), then unpacked into $RUNTIMES_CACHE/root/{jdk,dotnet,rust}, which
# <out> links to. All three are musl programs: on the host they run through
# /lib/ld-musl-x86_64.so.1 with W30's musl libstdc++ and libgcc_s
# (make gcc), as they will on Burrow in W45-W47. The one thing built here is
# OpenSSL shared (W29's pinned 3.5.9, with W30's cross GCC) into
# $RUNTIMES_CACHE/root/lib: the .NET SDK loads libssl.so.3 at start and
# aborts without one ("No usable version of libssl was found"). Its legacy
# provider goes to lib/ossl-modules (W48-S03): .NET loads it for DES, RC2
# and old PFX files, as Alpine ships it; OPENSSL_MODULES names the folder,
# since the library's built-in one is this build's.
# Never writes outside $RUNTIMES_CACHE and <out>.
# Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S02).
#
# Usage: scripts/runtimes.sh <out-link>
set -euo pipefail
OUT="${1:?usage: runtimes.sh <out-link>}"
CACHE="${RUNTIMES_CACHE:-$HOME/.cache/burrow-runtimes}"
ROOT="$CACHE/root"
JDK=25.0.5.1_2
JDK_TAG=jdk-25.0.5.1+2
JDK_SHA256=dbd75c6332ad995d20b6e25624b84652ef332d6babee4e9ddac3f36ee38d57be
DOTNET=10.0.404
DOTNET_SHA512=68ada5fd8fa2b65f55c3db1c2e773dfc9468c9828cbb56fc600151415cc2b116a32804f9aeeb82ca1a3229e3821af7b5b074d5e34487b2807630b5c00f51d801
RUST=1.100.1
RUST_SHA256=cbc3c78ee08680fd0132d1cee0554e89a8f0160ca10a264c5286317538087029
OPENSSL=3.5.9   # scripts/python.sh's pin
OPENSSL_SHA256=603f5602e2eef00d77fbd429d34dcd5822bb301757a1bc9cdb24c670f1eb859a
X="${GCC_CACHE:-$HOME/.cache/burrow-gcc}/build/cross/bin/x86_64-linux-musl"
mkdir -p "$CACHE/dl" "$ROOT"

# fetch <file> <url> <sum-command> <sum>: download once, check every time.
fetch() {
  local f="$CACHE/dl/$1"
  if [ ! -f "$f" ]; then
    echo "runtimes: downloading $1"
    curl -fsSL -o "$f.part" "$2"
    mv "$f.part" "$f"
  fi
  echo "$4  $f" | "$3" -c --quiet - || { echo "runtimes: $f does not match the pinned hash"; exit 1; }
}

jdk_tar="OpenJDK25U-jdk_x64_alpine-linux_hotspot_$JDK.tar.gz"
fetch "$jdk_tar" "https://github.com/adoptium/temurin25-binaries/releases/download/${JDK_TAG/+/%2B}/$jdk_tar" sha256sum "$JDK_SHA256"
if [ ! -x "$ROOT/jdk/bin/java" ]; then
  rm -rf "$ROOT/jdk" "$ROOT/$JDK_TAG"
  tar -C "$ROOT" -xzf "$CACHE/dl/$jdk_tar"
  mv "$ROOT/$JDK_TAG" "$ROOT/jdk"
fi

dotnet_tar="dotnet-sdk-$DOTNET-linux-musl-x64.tar.gz"
fetch "$dotnet_tar" "https://builds.dotnet.microsoft.com/dotnet/Sdk/$DOTNET/$dotnet_tar" sha512sum "$DOTNET_SHA512"
if [ ! -x "$ROOT/dotnet/dotnet" ]; then
  rm -rf "$ROOT/dotnet" && mkdir -p "$ROOT/dotnet"
  tar -C "$ROOT/dotnet" -xzf "$CACHE/dl/$dotnet_tar"
fi

rust_tar="rust-$RUST-x86_64-unknown-linux-musl.tar.xz"
fetch "$rust_tar" "https://static.rust-lang.org/dist/$rust_tar" sha256sum "$RUST_SHA256"
if [ ! -x "$ROOT/rust/bin/cargo" ]; then
  rm -rf "$ROOT/rust" "$CACHE/rust-unpack" && mkdir -p "$CACHE/rust-unpack"
  tar -C "$CACHE/rust-unpack" -xJf "$CACHE/dl/$rust_tar"
  "$CACHE/rust-unpack/rust-$RUST-x86_64-unknown-linux-musl/install.sh" \
    --prefix="$ROOT/rust" --disable-ldconfig --without=rust-docs,rust-docs-json-preview >/dev/null
  rm -rf "$CACHE/rust-unpack"
fi

ssl_tar="openssl-$OPENSSL.tar.gz"
fetch "$ssl_tar" "https://github.com/openssl/openssl/releases/download/openssl-$OPENSSL/$ssl_tar" sha256sum "$OPENSSL_SHA256"
if [ ! -f "$ROOT/lib/ossl-modules/legacy.so" ]; then
  [ -x "$X-gcc" ] || { echo "runtimes: no $X-gcc (make gcc builds W30's cross toolchain)"; exit 1; }
  log="$CACHE/openssl.log"
  rm -rf "$CACHE/openssl-$OPENSSL" && tar -C "$CACHE" -xzf "$CACHE/dl/$ssl_tar"
  (cd "$CACHE/openssl-$OPENSSL" && ./Configure linux-x86_64 shared no-tests no-docs \
      --prefix="$CACHE/openssl" --libdir=lib --openssldir=/etc/ssl CC="$X-gcc" AR="$X-ar" -O2 > "$log" 2>&1 &&
    make -j"$(nproc)" >> "$log" 2>&1 && make install_sw >> "$log" 2>&1) || { echo "runtimes: OpenSSL failed; see $log"; exit 1; }
  mkdir -p "$ROOT/lib/ossl-modules" && cp -L "$CACHE/openssl/lib/libssl.so.3" "$CACHE/openssl/lib/libcrypto.so.3" "$ROOT/lib/"
  cp -L "$CACHE/openssl/lib/ossl-modules/legacy.so" "$ROOT/lib/ossl-modules/"
  rm -rf "$CACHE/openssl-$OPENSSL" "$CACHE/openssl"
fi

ln -sfn "$ROOT" "$OUT"
echo "runtimes: JDK $JDK_TAG, .NET SDK $DOTNET, Rust $RUST, OpenSSL $OPENSSL in $ROOT"
