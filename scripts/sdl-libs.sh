# sdl-libs.sh - the packages of scripts/sdl.sh (W40-S01) in build order,
# sourced by it with emu-build.sh's auto and cmk defined: the X client
# libraries SDL's X11 driver links, zlib, libpng and FreeType, SDL2 and its
# satellites, user/emu's programs, then the tree for /opt/emu. Never run on
# its own. Docs: docs/04-plan/waves/WAVE-40-sdl-emulators.md.

# The X client libraries, shared under /opt/emu (GTK's are under /opt/gtk, a
# disk EMUDATA does not need).
auto xorgproto xorgproto-2024.1
auto xtrans xtrans-1.5.2
auto libXau libXau-1.0.12
auto libXdmcp libXdmcp-1.1.5 --disable-docs
auto pthread-stubs libpthread-stubs-0.5
auto xcb-proto xcb-proto-1.17.0 PYTHON=python3
auto libxcb libxcb-1.17.0 --disable-devel-docs --without-doxygen PYTHON=python3
auto libX11 libX11-1.8.12 --enable-malloc0returnsnull --disable-specs --without-xmlto --without-fop --disable-xf86bigfont
for x in libXext-1.3.6 libXrender-0.9.12 libXfixes-6.0.2 libXi-1.8.4 libXrandr-1.5.5 libXcursor-1.2.3 libXinerama-1.1.5; do
  auto "${x%-*}" "$x" --enable-malloc0returnsnull --disable-specs --disable-docs --without-xmlto --without-fop --without-asciidoc
done

# The C libraries.
if [ ! -f "$CACHE/stamp/emu-zlib" ]; then
  b="$CACHE/build/emu-zlib" && rm -rf "$b" && cp -R "$CACHE/src/zlib-1.3.1" "$b"
  (cd "$b" && ./configure --prefix=$P --shared > configure.log 2>&1 && make -j"$JOBS" > make.log 2>&1 &&
    make install DESTDIR="$STAGE" > install.log 2>&1) || fail zlib "$b/make.log"
  touch "$CACHE/stamp/emu-zlib" && echo "emu: zlib"
fi
auto libpng libpng-1.6.59
auto freetype freetype-2.15.0 --with-zlib=yes --with-png=yes --with-harfbuzz=no --with-brotli=no --with-bzip2=no

# W40-S05: Mesa's GL and KHR headers, so SDL builds GLX in (make mesa
# installs the same ones with Mesa).
mkdir -p "$STAGE$P/include/GL" "$STAGE$P/include/KHR"
cp "$CACHE"/src/mesa-26.2.8/include/GL/{gl.h,glext.h,glx.h,glxext.h} "$STAGE$P/include/GL/"
cp "$CACHE"/src/mesa-26.2.8/include/KHR/khrplatform.h "$STAGE$P/include/KHR/"
[ -f "$CACHE/stamp/emu-SDL2-gl" ] || rm -f "$CACHE/stamp/emu-SDL2" # built before it had the headers
touch "$CACHE/stamp/emu-SDL2-gl"

# W40-S02: Burrow's console driver (user/emu/sdl) into SDL's tree, the
# patch once per unpacked tree; SDL is built again when either changes.
S="$CACHE/src/SDL2-2.32.10"
if [ ! -f "$S/.burrowfb" ]; then
  patch -d "$S" -p1 < "$ROOT/user/emu/sdl/burrowfb.patch" > "$CACHE/build/burrowfb-patch.log" 2>&1 ||
    fail "the burrowfb patch" "$CACHE/build/burrowfb-patch.log"
  touch "$S/.burrowfb"
fi
mkdir -p "$S/src/video/burrowfb" && cp "$ROOT/user/emu/sdl/SDL_burrowfb.c" "$S/src/video/burrowfb/"
fbsum=$(cat "$ROOT"/user/emu/sdl/* | sha256sum | cut -c1-16)
[ "$(cat "$CACHE/stamp/emu-SDL2" 2> /dev/null)" = "$fbsum" ] || rm -f "$CACHE/stamp/emu-SDL2"

# SDL2: X11 linked, OSS, OpenGL loaded when asked for (Mesa, S05); its tests
# installed for testsprite2 and testgamecontroller (SDL links its tests
# with the static library, so it is built too; only the shared one ships).
cmk SDL2 SDL2-2.32.10 -DCMAKE_C_FLAGS="-I$STAGE$P/include" -DCMAKE_REQUIRED_INCLUDES="$STAGE$P/include" -DSDL_SHARED=ON -DSDL_STATIC=ON -DSDL_TEST=ON -DSDL_TESTS=ON -DSDL_INSTALL_TESTS=ON \
  -DSDL_X11=ON -DSDL_X11_SHARED=OFF -DSDL_X11_XSCRNSAVER=OFF -DSDL_X11_XSHAPE=OFF -DSDL_X11_XDBE=OFF \
  -DSDL_OSS=ON -DSDL_ALSA=OFF -DSDL_PULSEAUDIO=OFF -DSDL_PIPEWIRE=OFF -DSDL_JACK=OFF -DSDL_SNDIO=OFF -DSDL_ESD=OFF \
  -DSDL_ARTS=OFF -DSDL_NAS=OFF -DSDL_LIBSAMPLERATE=OFF -DSDL_WAYLAND=OFF -DSDL_KMSDRM=OFF -DSDL_VULKAN=OFF \
  -DSDL_OPENGLES=OFF -DSDL_OPENGL=ON -DSDL_DBUS=OFF -DSDL_IBUS=OFF -DSDL_LIBUDEV=OFF -DSDL_RPATH=ON
echo "$fbsum" > "$CACHE/stamp/emu-SDL2"
auto SDL2_net SDL2_net-2.2.0
auto SDL2_image SDL2_image-2.8.8 --disable-jpg --disable-tif --disable-webp --disable-avif --disable-jxl --disable-qoi \
  --enable-png --disable-png-shared --enable-stb-image=no
auto SDL2_ttf SDL2_ttf-2.24.0 --disable-harfbuzz --disable-freetype-builtin --disable-harfbuzz-builtin
auto SDL2_mixer SDL2_mixer-2.8.1 --disable-music-opus --disable-music-mod-xmp --disable-music-mod-modplug \
  --disable-music-midi-fluidsynth --enable-music-midi-timidity --disable-music-flac-libflac --enable-music-flac-drflac \
  --disable-music-mp3-mpg123 --enable-music-mp3-minimp3 --disable-music-ogg-vorbis --enable-music-ogg-stb \
  --disable-music-gme --disable-music-wavpack
# The satellites' CMake files name /opt/emu/lib, where nothing is on the
# build machine; relative to their own place they find the staged ones
# (W40-S04: Chocolate Doom's find_package(SDL2_mixer)).
sed -i 's|^set(libdir "/opt/emu/lib")|set(libdir "${prefix}/lib")|' "$L"/cmake/SDL2_*/sdl2_*-config.cmake

# user/emu's programs (sdltest), built against the staged SDL (its flags
# by hand: sdl2.pc's rpath would name the staging tree).
mkdir -p "$STAGE$P/bin"
for c in "$ROOT"/user/emu/*.c; do
  [ -f "$c" ] || continue
  n=$(basename "$c" .c)
  $T-gcc -O2 -Wall -Werror -D_REENTRANT -I"$STAGE$P/include/SDL2" -o "$STAGE$P/bin/$n" "$c" -L"$L" -lSDL2 -lm     -Wl,-rpath,$P/lib -Wl,-rpath-link,"$L" || { echo "sdl: $n failed to build"; exit 1; }
done

# The tree for /opt/emu: the libraries, user/emu's programs, and the SDL
# tests the smokes and a player use (each links SDL statically, 2 MB) with
# the pictures and sounds they load.
SDL_TESTS="testsprite2 testaudioinfo testgamecontroller testjoystick testkeys testdraw2 testgl2 testrendercopyex testmultiaudio"
SDL_DATA="icon.bmp sample.bmp sample.wav moose.dat controllermap.bmp controllermap_back.bmp axis.bmp button.bmp"
rm -rf "$OUT/lib" "$OUT/bin" "$OUT/share"
mkdir -p "$OUT/lib" "$OUT/bin" "$OUT/share/sdl-tests"
cp -a "$L"/*.so* "$OUT/lib/"
for c in "$ROOT"/user/emu/*.c; do cp "$STAGE$P/bin/$(basename "$c" .c)" "$OUT/bin/"; done
tdir="$STAGE$P/libexec/installed-tests/SDL2"
for t in $SDL_TESTS $SDL_DATA; do
  cp "$tdir/$t" "$OUT/share/sdl-tests/" || { echo "sdl: SDL's $t was not installed in $tdir"; exit 1; }
done
find "$OUT/lib" "$OUT/bin" "$OUT/share/sdl-tests" -type f -exec sh -c 'case "$(head -c 4 "$1" | od -An -c | tr -d " ")" in 177ELF) "$2" --strip-unneeded "$1";; esac' _ {} "$STRIP" \;
echo "sdl: $(du -sm "$OUT" | cut -f1) MiB in $OUT"
