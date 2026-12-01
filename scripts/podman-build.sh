# podman-build.sh - the build steps of scripts/podman.sh (W41-S01), sourced
# by it with the pinned sources in $CACHE/dl. C libraries go static into
# $STAGE (never shipped); programs go into $OUT (/opt/pod). podman's cgo
# (rootless re-exec, sqlite) and every C tool use W30's musl cross GCC and
# link static. Each step leaves a stamp in $CACHE/stamp. Never run on its own.
# Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S01).

export PKG_CONFIG_LIBDIR="$STAGE/lib/pkgconfig:$STAGE/share/pkgconfig" PKG_CONFIG_PATH= PKG_CONFIG_SYSROOT_DIR=
done_() { touch "$CACHE/stamp/$1" && echo "podman: $1"; }
have() { [ -f "$CACHE/stamp/$1" ]; }

# auto: an autotools library or tool, static, into $STAGE
auto() { # stamp src [configure arguments]
  local name=$1 src=$2
  shift 2
  have "$name" && return
  local b="$CACHE/build/$name"
  rm -rf "$b" && mkdir -p "$b"
  (cd "$b" && CC="$T-gcc" AR="$T-ar" RANLIB="$T-ranlib" CFLAGS="-O2 -I$STAGE/include" LDFLAGS="-L$STAGE/lib" \
    "$CACHE/src/$src/configure" --host=x86_64-linux-musl --prefix="$STAGE" --enable-static --disable-shared "$@" \
    > configure.log 2>&1) || fail "$name configure" "$b/configure.log"
  # MAKE_LDFLAGS: link flags for libtool only (-all-static), which configure's own tests refuse
  make -C "$b" -j"$JOBS" ${MAKE_LDFLAGS:+LDFLAGS="$MAKE_LDFLAGS"} > "$b/make.log" 2>&1 || fail "$name build" "$b/make.log"
  make -C "$b" install ${MAKE_LDFLAGS:+LDFLAGS="$MAKE_LDFLAGS"} > "$b/install.log" 2>&1 || fail "$name install" "$b/install.log"
  done_ "$name"
}

# --- nft: libmnl, libnftnl, jansson, nftables (mini-gmp, no readline)
unpack libmnl-1.0.5.tar.bz2 libmnl-1.0.5
unpack libnftnl-1.3.2.tar.xz libnftnl-1.3.2
unpack jansson-2.15.1.tar.gz jansson-2.15.1
unpack nftables-1.1.7.tar.xz nftables-1.1.7
auto libmnl libmnl-1.0.5
auto libnftnl libnftnl-1.3.2
auto jansson jansson-2.15.1
MAKE_LDFLAGS="-L$STAGE/lib -all-static" auto nftables nftables-1.1.7 --with-mini-gmp --without-cli --with-json --disable-man-doc
if ! have nft-installed; then
  install -m 0755 "$STAGE/sbin/nft" "$OUT/bin/nft" && "$T-strip" "$OUT/bin/nft" && done_ nft-installed
fi

# --- GLib static for conmon: pcre2, libffi, then GLib by meson (no tests, no introspection)
unpack pcre2-10.49.tar.bz2 pcre2-10.49
unpack libffi-3.8.1.tar.gz libffi-3.8.1
unpack glib-2.90.1.tar.xz glib-2.90.1
auto pcre2 pcre2-10.49 --disable-pcre2grep-jit
auto libffi libffi-3.8.1 --disable-docs
if ! have glib; then
  b="$CACHE/build/glib"
  rm -rf "$b"
  cat > "$CACHE/build/pod-cross.ini" <<EOF
[binaries]
c = '$T-gcc'
cpp = '$T-g++'
ar = '$T-ar'
strip = '$T-strip'
pkg-config = 'pkg-config'
[built-in options]
c_args = ['-O2', '-I$STAGE/include']
c_link_args = ['-L$STAGE/lib', '-static']
[properties]
needs_exe_wrapper = true
[host_machine]
system = 'linux'
cpu_family = 'x86_64'
cpu = 'x86_64'
endian = 'little'
EOF
  "$GTKC/venv/bin/meson" setup "$b" "$CACHE/src/glib-2.90.1" --cross-file "$CACHE/build/pod-cross.ini" --prefix="$STAGE" \
    --libdir=lib --buildtype=release --default-library=static -Dtests=false -Dintrospection=disabled -Dnls=disabled \
    -Dselinux=disabled -Dxattr=false -Dlibmount=disabled -Dman-pages=disabled -Ddocumentation=false -Dsysprof=disabled \
    -Dglib_debug=disabled > "$CACHE/build/glib.log" 2>&1 || fail "glib configure" "$CACHE/build/glib.log"
  ninja -C "$b" install >> "$CACHE/build/glib.log" 2>&1 || fail "glib build" "$CACHE/build/glib.log"
  done_ glib
fi

# --- conmon: static over GLib, without systemd or libseccomp's notify
unpack conmon-2.2.1.tar.gz conmon-2.2.1
if ! have conmon; then
  c="$CACHE/src/conmon-2.2.1"
  make -C "$c" clean > /dev/null 2>&1 || true
  make -C "$c" -j"$JOBS" bin/conmon CC="$T-gcc" PKG_CONFIG="pkg-config --static" DISABLE_SYSTEMD=1 \
    LDFLAGS="-static -L$STAGE/lib" VERSION=2.2.1 GIT_COMMIT=v2.2.1 > "$CACHE/build/conmon.log" 2>&1 ||
    fail "conmon build" "$CACHE/build/conmon.log"
  install -m 0755 "$c/bin/conmon" "$OUT/libexec/podman/conmon" && "$T-strip" "$OUT/libexec/podman/conmon"
  done_ conmon
fi

# --- catatonit: one C file, its version given here
unpack catatonit-0.2.1.tar.gz catatonit-0.2.1
if ! have catatonit; then
  mkdir -p "$CACHE/build/catatonit"
  sed 's/@PACKAGE_NAME@/catatonit/; s/@PACKAGE_VERSION@/0.2.1/; s|@PACKAGE_BUGREPORT@|https://github.com/openSUSE/catatonit/issues|; s|@PACKAGE_URL@|https://github.com/openSUSE/catatonit|' \
    "$CACHE/src/catatonit-0.2.1/config.h.in" > "$CACHE/build/catatonit/config.h" # configure's substitutions
  "$T-gcc" -O2 -static -I"$CACHE/build/catatonit" -o "$OUT/libexec/podman/catatonit" "$CACHE/src/catatonit-0.2.1/catatonit.c" \
    > "$CACHE/build/catatonit.log" 2>&1 || fail "catatonit build" "$CACHE/build/catatonit.log"
  "$T-strip" "$OUT/libexec/podman/catatonit"
  done_ catatonit
fi

# --- passt and pasta
unpack passt-2026_10_02.cba3570.tar.xz passt-2026_10_02.cba3570
if ! have passt; then
  c="$CACHE/src/passt-2026_10_02.cba3570"
  make -C "$c" clean > /dev/null 2>&1 || true
  make -C "$c" -j"$JOBS" passt CC="$T-gcc" LDFLAGS=-static > "$CACHE/build/passt.log" 2>&1 || fail "passt build" "$CACHE/build/passt.log"
  install -m 0755 "$c/passt" "$OUT/libexec/podman/passt" && "$T-strip" "$OUT/libexec/podman/passt"
  ln -sf passt "$OUT/libexec/podman/pasta"
  done_ passt
fi

# --- netavark and aardvark-dns: Rust for musl, protoc for netavark's gRPC
unpack protoc-36.2-linux-x86_64.zip protoc-36.2
unpack netavark-2.1.0.tar.gz netavark-2.1.0
unpack aardvark-dns-2.1.0.tar.gz aardvark-dns-2.1.0
rust() { # stamp src binary
  have "$1" && return
  (cd "$CACHE/src/$2" && PROTOC="$CACHE/src/protoc-36.2/bin/protoc" "$CARGO" build --release --locked \
    --target x86_64-unknown-linux-musl > "$CACHE/build/$1.log" 2>&1) || fail "$1 build" "$CACHE/build/$1.log"
  install -m 0755 "$CACHE/src/$2/target/x86_64-unknown-linux-musl/release/$3" "$OUT/libexec/podman/$3"
  strip "$OUT/libexec/podman/$3"
  done_ "$1"
}
rust netavark netavark-2.1.0 netavark
if [ ! -f "$CACHE/src/aardvark-dns-2.1.0/.burrow-patched" ]; then # libc's crate has no close_range for musl
  patch -d "$CACHE/src/aardvark-dns-2.1.0" -p1 < "$REPO/user/pod/patches/aardvark-close-range.patch" > /dev/null &&
    touch "$CACHE/src/aardvark-dns-2.1.0/.burrow-patched"
fi
rust aardvark-dns aardvark-dns-2.1.0 aardvark-dns

# --- podman and rootlessport: Go 1.26.8, cgo static through the cross GCC, with
# libseccomp (static) for the containers' filters
unpack libseccomp-2.6.2.tar.gz libseccomp-2.6.2
auto libseccomp libseccomp-2.6.2
unpack podman-6.2.1.tar.gz podman-6.2.1
gobuild() { # stamp package output
  have "$1" && return
  local x=go.podman.io/podman/v6/libpod
  (cd "$CACHE/src/podman-6.2.1" && GOTOOLCHAIN=$GOVER CGO_ENABLED=1 CC="$T-gcc" GOOS=linux GOARCH=amd64 \
    CGO_CFLAGS="-I$STAGE/include" CGO_LDFLAGS="-L$STAGE/lib" \
    go build -trimpath -tags "grpcnotrace containers_image_openpgp exclude_graphdriver_btrfs netgo osusergo seccomp" \
    -ldflags "-s -w -linkmode external -extldflags -static -X $x/config._installPrefix=$P \
      -X $x/config._etcDir=$P/etc -X go.podman.io/common/pkg/config.additionalHelperBinariesDir=$P/libexec/podman" \
    -o "$3" "$2" > "$CACHE/build/$1.log" 2>&1) || fail "$1 build" "$CACHE/build/$1.log"
  done_ "$1"
}
gobuild podman ./cmd/podman "$OUT/bin/podman"
gobuild rootlessport ./cmd/rootlessport "$OUT/libexec/podman/rootlessport"
