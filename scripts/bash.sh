#!/usr/bin/env bash
# bash.sh - fetch, verify and build bash for Burrow (W46-S01): bash 5.3 with
# its official patches (bash53-001..020) static for musl with musl-gcc, its
# bundled readline over a small static ncurses 6.5 (its wide library, the
# only one 6.5 builds; readline needs the termcap entry points only: no
# programs, no database), and the terminfo entries readline wants
# on Burrow's terminals, compiled by the host's tic into <out>/terminfo.
# scripts/mkroot.py puts bash on every ext2 root as /bin/bash and the
# entries in /usr/share/terminfo, where this ncurses looks first (then
# DEVDATA's /opt/dev/share/terminfo and PYDATA's). bash's own malloc is left
# out (--without-bash-malloc), as on every musl system.
# Downloads go once into $DEV_CACHE (default ~/.cache/burrow-dev) and are
# refused unless their sha256 matches the pin (taken from ftp.gnu.org and
# invisible-island.net on 2026-12-08). Never installs anything outside
# <out> and the cache.
# Docs: docs/04-plan/waves/WAVE-46-bash-gnu.md (S01), PORTING.md.
#
# Usage: scripts/bash.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: bash.sh <out-dir>}" && cd "$1" && pwd)"
CACHE="${DEV_CACHE:-$HOME/.cache/burrow-dev}"
CC="${MUSL_GCC:-musl-gcc}"
JOBS="${JOBS:-$(nproc)}"
BASH_V=5.3
BASH_SHA256=0d5cd86965f869a26cf64f4b71be7b96f90a3ba8b3d74e27e8e9d9d5550f31ba
# bash53-001 .. bash53-020, in order
PATCH_SHA256=(
  1f608434364af86b9b45c8b0ea3fb3b165fb830d27697e6cdfc7ac17dee3287f e385548a00130765ec7938a56fbdca52447ab41fabc95a25f19ade527e282001
  f245d9c7dc3f5a20d84b53d249334747940936f09dc97e1dcb89fc3ab37d60ed 9591d245045529f32f0812f94180b9d9ce9023f5a765c039b852e5dfc99747d0
  cca1ef52dbbf433bc98e33269b64b2c814028efe2538be1e2c9a377da90bc99d 29119addefed8eff91ae37fd51822c31780ee30d4a28376e96002706c995ff10
  c0976bbfffa1453c7cfdd62058f206a318568ff2d690f5d4fa048793fa3eb299 097cd723cbfb8907674ac32214063a3fd85282657ec5b4e544d2c0f719653fb4
  eee30fe78a4b0cb2fe20e010e00308899cfc613e0774ebb3c8557a1552f24f8c cf76f1cce2ea300c18bff9f002d21f280cc931acd17c28518110b93fe6e72569
  0298df8f5ea2a31d3be43ed7d269c5b3c7c342dd5b570bea7f64d66dcbbe7531 d71379b39bebaedaf123414414e77fb458a0a43b9ad3116594c6df7ca6754573
  042f9cda967e24bf4211944697441e93d06ff42b4b998629a98a1b249279f200 bd4360b401d38507e358783dcad8536a99c6789f0d3a5bd0cfb8c4a34144696c
  55b79ceee2fc27f6767eed697e939a7eb2fe2a28c01556bd75f18d581014f46e 9ea29b266b7d24cb34d0ff3f1c4631e4d527bfe2d1ef15d17cdb924bf31ef767
  443b927b45c1558ca72052410f8b8f6e5152b617ed707061a2781d4375b0d1c3 ae715d76c50341d7d7095e9a8d2eeed1ca9546152c2ac7289206f90cf30ac697
  a25c581e4d0057dea3833918438a930e2e86ee4c6dc17fe15267b7f04cbc4e3d df217ed3a9122aa2286d9b67bbe348661b6a9db262b580c29150dae55d532896
)
NCURSES=6.5
NCURSES_SHA256=136d91bc269a9a5785e5f9e980bc76ab57428f604ce3e5a5a90cebc767971cc6
TERMS=linux,st,st-256color,xterm,xterm-256color,screen,screen-256color,tmux,tmux-256color,vt100,vt220,dumb

command -v "$CC" > /dev/null || { echo "bash: no $CC (musl-tools)"; exit 1; }
command -v tic > /dev/null || { echo "bash: no tic on the host (ncurses-bin)"; exit 1; }

fetch() { # url file sha256
  if [ ! -f "$CACHE/dl/$2" ]; then
    mkdir -p "$(dirname "$CACHE/dl/$2")"
    echo "bash: downloading $1"
    curl -fsSL -o "$CACHE/dl/$2.part" "$1"
    mv "$CACHE/dl/$2.part" "$CACHE/dl/$2"
  fi
  echo "$3  $CACHE/dl/$2" | sha256sum -c --quiet - || { echo "bash: $2 does not match the pinned sha256"; exit 1; }
}
fail() { echo "bash: $1 failed; the end of $2:"; tail -40 "$2"; exit 1; }

fetch "https://ftp.gnu.org/gnu/bash/bash-$BASH_V.tar.gz" "bash-$BASH_V.tar.gz" "$BASH_SHA256"
for i in "${!PATCH_SHA256[@]}"; do
  p=$(printf 'bash53-%03d' $((i + 1)))
  fetch "https://ftp.gnu.org/gnu/bash/bash-$BASH_V-patches/$p" "bash53/$p" "${PATCH_SHA256[$i]}"
done
fetch "https://invisible-island.net/archives/ncurses/ncurses-$NCURSES.tar.gz" "ncurses-$NCURSES.tar.gz" "$NCURSES_SHA256"

B="$CACHE/build/bash"
SYS="$B/sys" # ncurses' static library and headers
STAMP="$B/stamp"
if [ ! -f "$STAMP" ] || [ "$0" -nt "$STAMP" ]; then
  rm -rf "$B" && mkdir -p "$B/ncurses" "$SYS"
  tar -xzf "$CACHE/dl/ncurses-$NCURSES.tar.gz" -C "$B" --no-same-owner
  tar -xzf "$CACHE/dl/bash-$BASH_V.tar.gz" -C "$B" --no-same-owner
  for i in "${!PATCH_SHA256[@]}"; do
    patch -d "$B/bash-$BASH_V" -p0 -s < "$CACHE/dl/bash53/$(printf 'bash53-%03d' $((i + 1)))" || { echo "bash: patch $((i + 1)) failed"; exit 1; }
  done
  log="$B/ncurses.log"
  (cd "$B/ncurses" && CC="$CC" CFLAGS="-O2" "$B/ncurses-$NCURSES/configure" --prefix="$SYS" \
    --without-shared --with-normal --without-debug --without-ada --without-cxx --without-cxx-binding \
    --without-manpages --without-progs --without-tests --disable-db-install --enable-pc-files=no \
    --with-default-terminfo-dir=/usr/share/terminfo \
    --with-terminfo-dirs=/usr/share/terminfo:/opt/dev/share/terminfo:/opt/python/share/terminfo:/lib/terminfo \
    > "$log" 2>&1 && make -j"$JOBS" libs >> "$log" 2>&1 && make install.libs install.includes >> "$log" 2>&1) ||
    fail ncurses "$log"
  log="$B/bash.log"
  # bash's configure runs its test programs: musl-gcc's static programs run on the host.
  (cd "$B/bash-$BASH_V" && CC="$CC" CFLAGS="-O2" CPPFLAGS="-I$SYS/include" LDFLAGS="-static -L$SYS/lib" \
    ./configure --prefix=/ --without-bash-malloc --enable-static-link --disable-nls --with-curses \
    bash_cv_termcap_lib=libncursesw > "$log" 2>&1 && make -j"$JOBS" >> "$log" 2>&1) || fail bash "$log"
  touch "$STAMP"
fi
mkdir -p "$OUT/terminfo"
cp "$B/bash-$BASH_V/bash" "$OUT/bash"
strip "$OUT/bash"
tic -x -o "$OUT/terminfo" -e "$TERMS" "$B/ncurses-$NCURSES/misc/terminfo.src" 2> "$B/tic.log" || fail tic "$B/tic.log"
file "$OUT/bash" | grep -q 'statically linked' || { echo "bash: $OUT/bash is not static"; exit 1; }
echo "bash: bash $BASH_V with $(( ${#PATCH_SHA256[@]} )) patches (static over ncurses $NCURSES) -> $OUT/bash, $(find "$OUT/terminfo" -type f | wc -l) terminfo entries"
