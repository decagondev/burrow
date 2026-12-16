# x11-basics.sh - the desktop's everyday tools (W50-S03), sourced by
# scripts/x11-apps.sh with its variables set: xclip (user/x11/patches/
# xclip-no-xmu.patch) and xsel for the clipboard, and slock, the screen
# lock (user/x11/slock-config.h), each a few C files built static by hand
# against the X stage's sysroot (their configure scripts only find X).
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
for p in xclip-0.13/xclip xsel-1.2.1/xsel slock-1.5/slock; do
  cp "$b/$p" "$OUT/bin/" && x86_64-linux-musl-strip "$OUT/bin/$(basename "$p")"
done
