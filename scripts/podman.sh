#!/usr/bin/env bash
# podman.sh - fetch, verify and build the container tools for Burrow
# (W41-S01): podman 6.2 (Go, static, cgo through W30's musl cross GCC),
# conmon over a static GLib, libseccomp (podman builds its containers'
# filters with it; W38 serves seccomp), netavark and aardvark-dns (Rust, rustup's musl
# target, protoc for netavark's gRPC), catatonit, nft (nftables with
# libnftnl, libmnl and jansson, static) and passt/pasta, all static, into
# <out> as /opt/pod: bin/podman, bin/nft, libexec/podman/<helpers>, and
# etc/containers from user/pod. runc is built for the host only, as the
# census's runtime (scripts/podman-host.sh). Every tarball is pinned by
# sha256 in ~/.cache/burrow-pod; Go's modules come through the Go proxy
# with go.sum, Rust's crates with --locked against Cargo.lock; podman 6.2
# wants Go 1.26.8, which GOTOOLCHAIN fetches (checked by Go's sum database).
# Each step leaves a stamp. Never installs anything outside <out>, the caches
# and Go's and cargo's own module caches.
# Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S01), PORTING.md.
#
# Usage: scripts/podman.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: podman.sh <out-dir>}" && cd "$1" && pwd)"
REPO="$(cd "$(dirname "$0")/.." && pwd)"
CACHE="${POD_CACHE:-$HOME/.cache/burrow-pod}"
GCCC="${GCC_CACHE:-$HOME/.cache/burrow-gcc}"
GTKC="${GTK_CACHE:-$HOME/.cache/burrow-gtk}"
T="$GCCC/build/cross/bin/x86_64-linux-musl"
CARGO="${CARGO:-$HOME/.cargo/bin/cargo}"
JOBS="${JOBS:-$(nproc)}"
P=/opt/pod
STAGE="$CACHE/stage" # static libraries the tools link (GLib, libmnl ...), never shipped
GOVER=go1.26.8

fail() { echo "podman: $1 failed; see $2"; tail -25 "$2"; exit 1; }
[ -x "$T-gcc" ] || { echo "podman: no musl cross GCC at $T-gcc (make gcc builds it)"; exit 1; }
[ -x "$CARGO" ] || { echo "podman: no cargo (rustup, then: rustup target add x86_64-unknown-linux-musl)"; exit 1; }
[ -x "$GTKC/venv/bin/meson" ] || { echo "podman: no meson in $GTKC/venv (make gtk sets it up)"; exit 1; }
command -v go > /dev/null || { echo "podman: no go on the host"; exit 1; }

# name sha256 url (podman's sources); GLib and its two libraries come from the GTK cache
SOURCES='
podman-6.2.1.tar.gz 10a56f6a36c4f7ea19956d7298615a6ff1f46978fc36d31dfe31be14899d10fb https://github.com/podman-container-tools/podman/archive/refs/tags/v6.2.1.tar.gz
conmon-2.2.1.tar.gz 814fb5979a3a4b8576b1f901e606b482bebb41cb7e57926e6d5765ee786b96d3 https://github.com/containers/conmon/archive/refs/tags/v2.2.1.tar.gz
netavark-2.1.0.tar.gz 96677048168ddd1abe313e4c2e17f1cace72b60ee1bac8ca12a4bd7dfcadfbbb https://github.com/containers/netavark/archive/refs/tags/v2.1.0.tar.gz
aardvark-dns-2.1.0.tar.gz daf871488603e659b0501224cf0731ac317809b1d1701fc061cb4f6ae39a894f https://github.com/containers/aardvark-dns/archive/refs/tags/v2.1.0.tar.gz
catatonit-0.2.1.tar.gz 771385049516fdd561fbb9164eddf376075c4c7de3900a8b18654660172748f1 https://github.com/openSUSE/catatonit/archive/refs/tags/v0.2.1.tar.gz
nftables-1.1.7.tar.xz a6fbf060d8d4fff001517a2b94f356bb4366bfbf0ba366366f9d27cc38caa58f https://www.netfilter.org/pub/nftables/nftables-1.1.7.tar.xz
libnftnl-1.3.2.tar.xz c97abc3409f8fa396b4462b2bb7f147a3a47a4ddc97cfa0b2f18890c9cfde8b0 https://www.netfilter.org/pub/libnftnl/libnftnl-1.3.2.tar.xz
libmnl-1.0.5.tar.bz2 274b9b919ef3152bfb3da3a13c950dd60d6e2bcd54230ffeca298d03b40d0525 https://www.netfilter.org/pub/libmnl/libmnl-1.0.5.tar.bz2
jansson-2.15.1.tar.gz 0c7114dc0b2d22a670724a1f95922029d7077c19dbf79a584cb8084d2f267f2f https://github.com/akheron/jansson/releases/download/v2.15.1/jansson-2.15.1.tar.gz
passt-2026_10_02.cba3570.tar.xz aa75616cc43925f0bd6c05bcfbbaecd77397c03d7bd23591b34ef535be5dfcdc https://passt.top/passt/snapshot/passt-2026_10_02.cba3570.tar.xz
runc-1.6.0.tar.gz e3ee6cd56e1a7ce9c21620d9a3dd04c18211ba369a8bc958c4c546d41f580ed5 https://github.com/opencontainers/runc/archive/refs/tags/v1.6.0.tar.gz
libseccomp-2.6.2.tar.gz 6b845d352c6d7887d8d134c43d86850d40f5dcee11ad1675c18197ae4d869d42 https://github.com/seccomp/libseccomp/releases/download/v2.6.2/libseccomp-2.6.2.tar.gz
protoc-36.2-linux-x86_64.zip 121f6c7afe1d4d0e3ea6aab9432038599250134cbf4474cb1167d2c7decd4278 https://github.com/protocolbuffers/protobuf/releases/download/v36.2/protoc-36.2-linux-x86_64.zip
'
GTK_SOURCES='
glib-2.90.1.tar.xz 93c941aa17d5eb1d53fe838365f29a8b4e539c222a256d974ec8f30fc413e396
pcre2-10.49.tar.bz2 53c156e1ba416a20da8e65395daa132da0d80e76910424caca3fcdae7831d384
libffi-3.8.1.tar.gz 81e879c094cc5ec3186c48510c6385ac6b3e866192e8bc71a35245703757ee40
'

mkdir -p "$CACHE/dl" "$CACHE/src" "$CACHE/build" "$CACHE/stamp" "$STAGE"
unpack() { # file dir: the archive's tree in $CACHE/src
  [ -d "$CACHE/src/$2" ] && return
  case "$1" in
    *.zip) mkdir -p "$CACHE/src/$2" && python3 -m zipfile -e "$CACHE/dl/$1" "$CACHE/src/$2" &&
      { [ ! -d "$CACHE/src/$2/bin" ] || chmod +x "$CACHE/src/$2"/bin/*; } ;; # no unzip on the host; zipfile drops modes
    *) tar -xf "$CACHE/dl/$1" -C "$CACHE/src" --no-same-owner ;;
  esac
}
while read -r name sum url; do
  [ -n "$name" ] || continue
  if [ ! -f "$CACHE/dl/$name" ]; then
    echo "podman: downloading $url"
    curl -fsSL -o "$CACHE/dl/$name.part" "$url" && mv "$CACHE/dl/$name.part" "$CACHE/dl/$name"
  fi
  echo "$sum  $CACHE/dl/$name" | sha256sum -c --quiet - || { echo "podman: $name does not match the pinned sha256"; exit 1; }
done <<< "$SOURCES"
while read -r name sum; do
  [ -n "$name" ] || continue
  f="$GTKC/dl/$name"
  [ -f "$f" ] || { echo "podman: $f missing (make gtk fetches it)"; exit 1; }
  echo "$sum  $f" | sha256sum -c --quiet - || { echo "podman: $name does not match the pinned sha256"; exit 1; }
  [ -f "$CACHE/dl/$name" ] || cp "$f" "$CACHE/dl/$name"
done <<< "$GTK_SOURCES"

mkdir -p "$OUT/bin" "$OUT/libexec/podman" "$OUT/etc"
# shellcheck source=scripts/podman-build.sh
. "$REPO/scripts/podman-build.sh"

# the tree: helpers where containers.conf's helper_binaries_dir says, the configuration from the repository
rm -rf "$OUT/etc/containers" && cp -R "$REPO/user/pod/etc/containers" "$OUT/etc/containers"
cp "$REPO/user/pod/pod.env" "$OUT/pod.env"
echo "podman: $(du -sh "$OUT" | cut -f1) in $OUT"
