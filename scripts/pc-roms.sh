#!/usr/bin/env bash
# pc-roms.sh - put 86Box's own ROM set (roms v6.0: the machines' BIOSes,
# video and sound cards' ROMs) into the user's ROM folder, <user-roms>/pc,
# for 86Box on Burrow (W40-S09). Most of these ROMs are not free: Burrow
# never ships them, and this script is only ever run by its user, on their
# own machine (`make pc-roms`), never by make test or a release build. The
# archive is pinned by sha256 (as first downloaded on 2026-11-30) and cached
# in $EMU_CACHE/dl. Files already in <user-roms>/pc are left as they are.
# Docs: docs/04-plan/waves/WAVE-40-sdl-emulators.md (S09), user/emu/roms/README.txt.
#
# Usage: scripts/pc-roms.sh <user-roms-dir>
set -euo pipefail
DEST="${1:?usage: pc-roms.sh <user-roms-dir>}/pc"
CACHE="${EMU_CACHE:-$HOME/.cache/burrow-emu}"
FILE=86box-roms-6.0.tar.gz
SUM=38fccaf4a7b48e581ccdfee2dc3cc0545e7d3a778bc25611e902a117eec571e6
URL=https://github.com/86Box/roms/archive/refs/tags/v6.0.tar.gz
src="$CACHE/dl/$FILE"
mkdir -p "$CACHE/dl" "$DEST"
if [ ! -f "$src" ]; then
  echo "pc-roms: downloading $URL"
  curl -fsSL -o "$src.part" "$URL" && mv "$src.part" "$src"
fi
echo "$SUM  $src" | sha256sum -c --quiet - || { echo "pc-roms: $FILE does not match the pinned sha256"; exit 1; }
# roms-6.0/<area>/... -> <user-roms>/pc/<area>/..., the layout 86Box's ROM path wants
tar -xzf "$src" -C "$DEST" --strip-components=1 --skip-old-files --no-same-owner \
  --exclude='roms-6.0/.github' --exclude='roms-6.0/README*' --exclude='roms-6.0/LICENSE*'
echo "pc-roms: $(find "$DEST" -type f | wc -l) files, $(du -sm "$DEST" | cut -f1) MiB in $DEST"
