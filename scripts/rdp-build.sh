# rdp-build.sh - FreeRDP's build and the tree for /opt/emu (W49-S01),
# sourced by scripts/rdp.sh with emu-build.sh's cmk defined and the X
# libraries and OpenSSL already in $STAGE. Clients: xfreerdp (X11) and
# sdl-freerdp (FreeRDP's SDL2 client, deprecated upstream in favour of SDL3,
# but Burrow's burrowfb console driver is SDL2's). Servers, for the host's
# test runs only: freerdp-shadow-cli (shares an X display) and
# sfreerdp-server (the sample server, which also plays a test sound), and
# since W49-S03 user/emu/rdp: rdptestd (the host's server for the channels)
# and xclipt (the X clipboard from a shell, for Burrow).
# Never run on its own. Docs: docs/04-plan/waves/WAVE-49-rdp.md.

S="$CACHE/src/freerdp-$FREERDP"
# FreeRDP's patches, once per unpacked tree (BUG-0217).
for pa in "$ROOT"/user/emu/patches/freerdp-*.patch; do
  [ -f "$S/.$(basename "$pa")" ] && continue
  patch -d "$S" -p1 < "$pa" > "$CACHE/build/freerdp-patch.log" 2>&1 || fail "$(basename "$pa")" "$CACHE/build/freerdp-patch.log"
  touch "$S/.$(basename "$pa")" && rm -f "$CACHE/stamp/emu-freerdp"
done
cmk freerdp "freerdp-$FREERDP" \
  -DWITH_X11=ON -DWITH_CLIENT=ON -DWITH_CLIENT_SDL=ON -DWITH_CLIENT_SDL2=ON -DWITH_CLIENT_SDL3=OFF \
  -DWITH_SDL_LINK_SHARED=ON -DWITH_SERVER=ON -DWITH_SHADOW=ON -DWITH_SHADOW_X11=ON -DWITH_SAMPLE=ON \
  -DWITH_PROXY=OFF -DWITH_PLATFORM_SERVER=OFF -DWITH_WAYLAND=OFF -DWITH_XV=OFF \
  -DWITH_OSS=ON -DOSS_INCLUDE_DIRS="$GCCC/build/sysroot/usr/include" -DWITH_ALSA=OFF -DWITH_PULSE=OFF -DWITH_SNDIO=OFF -DWITH_CUPS=OFF -DWITH_PCSC=OFF \
  -DWITH_SMARTCARD_EMULATE=OFF -DWITH_PKCS11=OFF -DWITH_KRB5=OFF -DWITH_AAD=OFF -DWITH_JSON_DISABLED=ON \
  -DWITH_URIPARSER=OFF -DWITH_WEBVIEW=OFF -DWITH_FFMPEG=OFF -DWITH_SWSCALE=OFF -DWITH_DSP_FFMPEG=OFF \
  -DWITH_VIDEO_FFMPEG=OFF -DWITH_OPENH264=OFF -DWITH_FUSE=OFF -DWITH_LIBSYSTEMD=OFF -DCHANNEL_URBDRC=OFF \
  -DWITH_OPUS=OFF -DWITH_GSM=OFF -DWITH_LAME=OFF -DWITH_FAAD2=OFF -DWITH_FAAC=OFF -DWITH_SOXR=OFF \
  -DWITH_JPEG=OFF -DWITH_CAIRO=OFF -DWITH_MANPAGES=OFF -DWITH_INTERNAL_MD4=ON -DWITH_INTERNAL_MD5=ON \
  -DWITH_INTERNAL_RC4=ON -DWITH_UNICODE_BUILTIN=ON -DWITH_CCACHE=OFF -DWITH_CLANG_FORMAT=OFF \
  -DWITH_VERBOSE_WINPR_ASSERT=OFF -DBUILD_TESTING=OFF -DWITH_WINPR_TOOLS=ON -DWITH_ABSOLUTE_PLUGIN_LOAD_PATHS=ON

# W49-S03: user/emu/rdp's programs against the staged libraries: xclipt (the
# X clipboard from a shell, for Burrow) and rdptestd (the host's test server
# for the clipboard, a drive, sound and resizes, run by rdp-smoke through
# musl's loader like FreeRDP's own servers; never run on Burrow).
FI="$STAGE$P/include"
rdpcc() { # out sources... -- libraries
  local out=$1; shift
  "$T-gcc" -O2 -Wall -Werror -Wno-deprecated-declarations -std=gnu2x -I"$FI" -I"$FI/freerdp3" -I"$FI/winpr3" -o "$STAGE$P/bin/$out" "$@" \
    -L"$L" -Wl,-rpath,$P/lib -Wl,-rpath-link,"$L" || { echo "rdp: $out did not build"; exit 1; }
}
rdpcc xclipt "$ROOT/user/emu/rdp/xclipt.c" -lX11
rdpcc rdptestd "$ROOT/user/emu/rdp/rdptestd.c" "$ROOT/user/emu/rdp/rdptestd-channels.c" "$ROOT/user/emu/rdp/rdptestd-sound.c" "$ROOT/user/emu/rdp/rdptestd-bench.c" \
  "$ROOT/user/emu/rdp/rdptestd-rail.c" "$ROOT/user/emu/rdp/rdptestd-railwin.c" "$ROOT/user/emu/rdp/rdptestd-keys.c" "$ROOT/user/emu/rdp/rdptestd-say.c" \
  -lfreerdp-server3 -lfreerdp3 -lwinpr3 -lm

# The tree: the clients, the host-only servers, winpr-makecert and
# winpr-hash (the smokes make the server's certificate and NTLM hashes
# with them), every FreeRDP library, OpenSSL, the X libraries FreeRDP adds (XTest, XDamage).
mkdir -p "$OUT/bin" "$OUT/lib"
for b in xfreerdp sdl-freerdp freerdp-shadow-cli sfreerdp-server rdptestd xclipt winpr-makecert winpr-hash; do
  [ -f "$STAGE$P/bin/$b" ] || { echo "rdp: $b was not built"; exit 1; }
  cp "$STAGE$P/bin/$b" "$OUT/bin/" && "$T-strip" --strip-unneeded "$OUT/bin/$b"
done
for l in libfreerdp3 libfreerdp-client3 libfreerdp-server3 libfreerdp-shadow3 libfreerdp-shadow-subsystem3 \
  libwinpr3 libwinpr-tools3 librdtk0 libssl libcrypto libXtst libXdamage; do
  for f in "$L/$l".so*; do
    [ -e "$f" ] || continue
    cp -P "$f" "$OUT/lib/"
    [ -L "$f" ] || "$T-strip" --strip-unneeded "$OUT/lib/$(basename "$f")"
  done
done
[ -d "$L/freerdp3" ] && { rm -rf "$OUT/lib/freerdp3" && cp -R "$L/freerdp3" "$OUT/lib/"; }
echo "rdp: FreeRDP $FREERDP, $(du -sm "$OUT/lib" | cut -f1) MiB of libraries in $OUT"
