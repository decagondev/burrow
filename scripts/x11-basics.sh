# x11-basics.sh - the desktop's everyday tools (W50-S03), sourced by
# scripts/x11-apps.sh with its variables set: xclip (user/x11/patches/
# xclip-no-xmu.patch) and xsel for the clipboard, and slock, the screen
# lock (user/x11/slock-config.h); since S04 slstatus for dwm's bar
# (user/x11/slstatus-config.h), xrandr, and xset (user/x11/patches/
# xset-no-xmu.patch); since W56-S02 setxkbmap, with libxkbfile's sources
# compiled in, which startx sets the keyboard layout with. Each is a few C files built static by hand against the
# X stage's sysroot (their configure scripts only find X).
# slock lands in $OUT/bin too; mkroot.py puts a set-user-id copy in an ext2
# root's /usr/bin, where it can read /etc/shadow. Builds in copies of the
# sources; never edits them. Docs: docs/04-plan/waves/WAVE-50-everyday-basics.md.

b="$CACHE/build/xbasics"
if [ ! -f "$CACHE/stamp/xbasics" ]; then
  rm -rf "$b" && mkdir -p "$b"
  cp -R "$CACHE/src/xclip-0.13" "$CACHE/src/xsel-1.2.1" "$CACHE/src/slock-1.5" "$b/"
  patch -d "$b/xclip-0.13" -p1 -s < "$ROOT/user/x11/patches/xclip-no-xmu.patch"
  (cd "$b/xclip-0.13" && "$CC" -static -O2 $XINCS -DPACKAGE_NAME='"xclip"' -DPACKAGE_VERSION='"0.13"' \
     -o xclip xclip.c xclib.c xcprint.c $XLIBS) > "$b/xclip.log" 2>&1 || fail xclip "$b/xclip.log"
  printf '#define VERSION "1.2.1"\n#define AUTHOR "Conrad Parker <conrad@vergenet.net>"\n' > "$b/xsel-1.2.1/config.h"
  (cd "$b/xsel-1.2.1" && "$CC" -static -O2 $XINCS -I. -DHAVE_CONFIG_H -o xsel xsel.c $XLIBS) > "$b/xsel.log" 2>&1 || fail xsel "$b/xsel.log"
  cp "$ROOT/user/x11/slock-config.h" "$b/slock-1.5/config.h"
  (cd "$b/slock-1.5" && "$CC" -static -O2 -std=c99 $XINCS -I. -DVERSION='"1.5"' -D_DEFAULT_SOURCE -DHAVE_SHADOW_H \
     -o slock slock.c -lXrandr $XLIBS) > "$b/slock.log" 2>&1 || fail slock "$b/slock.log"
  touch "$CACHE/stamp/xbasics"
  echo "x11: xclip, xsel, slock"
fi
b4="$CACHE/build/xbasics4"
if [ ! -f "$CACHE/stamp/xbasics4" ]; then # W50-S04
  rm -rf "$b4" && mkdir -p "$b4"
  cp -R "$CACHE/src/slstatus-1.1" "$CACHE/src/xset-1.2.6" "$CACHE/src/xrandr-1.5.4" "$b4/"
  cp "$ROOT/user/x11/slstatus-config.h" "$b4/slstatus-1.1/config.h"
  (cd "$b4/slstatus-1.1" && "$CC" -static -Os -std=c99 $XINCS -I. -D_DEFAULT_SOURCE -DVERSION='"1.1"' \
     -o slstatus slstatus.c util.c components/*.c $XLIBS) > "$b4/slstatus.log" 2>&1 || fail slstatus "$b4/slstatus.log"
  patch -d "$b4/xset-1.2.6" -p1 -s < "$ROOT/user/x11/patches/xset-no-xmu.patch"
  (cd "$b4/xset-1.2.6" && "$CC" -static -O2 $XINCS -DPACKAGE_STRING='"xset 1.2.6"' -DHAVE_USLEEP -DHAVE_X11_XKBLIB_H \
     -DHAVE_X11_EXTENSIONS_DPMS_H -o xset xset.c $XLIBS) > "$b4/xset.log" 2>&1 || fail xset "$b4/xset.log"
  (cd "$b4/xrandr-1.5.4" && "$CC" -static -O2 $XINCS -DVERSION='"1.5.4"' -o xrandr xrandr.c -lXrandr -lm $XLIBS) \
    > "$b4/xrandr.log" 2>&1 || fail xrandr "$b4/xrandr.log"
  touch "$CACHE/stamp/xbasics4"
  echo "x11: slstatus, xset, xrandr"
fi
b5="$CACHE/build/setxkbmap"
if [ ! -f "$CACHE/stamp/setxkbmap" ]; then # W56-S02
  rm -rf "$b5" && mkdir -p "$b5"
  "$CC" -static -O2 $XINCS -I"$CACHE/src/libxkbfile-1.2.0/include" -I"$CACHE/src/libxkbfile-1.2.0/include/X11/extensions" \
    -DHAVE_STRNDUP=1 -DPACKAGE_STRING='"setxkbmap 1.3.5"' -DPACKAGE_VERSION='"1.3.5"' -DDFLT_XKB_CONFIG_ROOT='"/opt/x11/share/X11/xkb"' -DDFLT_XKB_RULES_FILE='"evdev"' \
    -o "$b5/setxkbmap" "$CACHE/src/setxkbmap-1.3.5/setxkbmap.c" "$CACHE"/src/libxkbfile-1.2.0/src/*.c -lXrandr $XLIBS \
    > "$b5/make.log" 2>&1 || fail setxkbmap "$b5/make.log"
  touch "$CACHE/stamp/setxkbmap"
  echo "x11: setxkbmap"
fi
cp "$b5/setxkbmap" "$OUT/bin/" && x86_64-linux-musl-strip "$OUT/bin/setxkbmap"
for p in xclip-0.13/xclip xsel-1.2.1/xsel slock-1.5/slock; do
  cp "$b/$p" "$OUT/bin/" && x86_64-linux-musl-strip "$OUT/bin/$(basename "$p")"
done
for p in slstatus-1.1/slstatus xset-1.2.6/xset xrandr-1.5.4/xrandr; do
  cp "$b4/$p" "$OUT/bin/" && x86_64-linux-musl-strip "$OUT/bin/$(basename "$p")"
done
