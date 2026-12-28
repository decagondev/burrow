#!/usr/bin/env bash
# noto.sh - the Noto fonts for Burrow's disks (W56-S01): the scripts in use
# today that DejaVu lacks, Noto Sans, Serif and Mono, and Noto Color Emoji
# (the bitmap CBDT build: st's libXft draws no COLRv1). scripts/noto.lock
# pins every file by commit and sha256; downloads go once into
# $FONTS_CACHE/dl (~/.cache/burrow-fonts). NOTO_CJK=1 adds Chinese,
# Japanese and Korean (19 MB more). Copies the fonts and their licence into
# <out>, and removes a CJK font left by an earlier run without the option.
# The CJK font is a collection (.ttc) saved as .otf: Qt looks for no .ttc.
# Never edits a font. Run by make x11 and make qt, and by make fonts for
# trees that are already built.
# Docs: docs/04-plan/waves/WAVE-56-everyday-pieces.md (S01).
#
# Usage: scripts/noto.sh <out-dir>...
#        scripts/noto.sh --relock    (hash the downloads of the lock's URLs again)
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
LOCK="$ROOT/scripts/noto.lock"
DL="${FONTS_CACHE:-$HOME/.cache/burrow-fonts}/dl"
mkdir -p "$DL"

fetch() { # file url
  [ -f "$DL/$1" ] && return
  curl -fsSL --retry 3 -o "$DL/$1.part" "$2" && mv "$DL/$1.part" "$DL/$1"
}

if [ "${1:-}" = --relock ]; then
  while IFS= read -r line; do
    case "$line" in '#'* | '') echo "$line"; continue ;; esac
    read -r kind file _ url <<< "$line"
    fetch "$file" "$url" || { echo "noto: cannot fetch $url" >&2; exit 1; }
    echo "$kind $file $(sha256sum "$DL/$file" | cut -d' ' -f1) $url"
  done < "$LOCK" > "$LOCK.new"
  mv "$LOCK.new" "$LOCK"
  echo "noto: $(grep -cE '^(font|cjk)' "$LOCK") fonts locked"
  exit
fi
[ $# -gt 0 ] || { echo "usage: noto.sh <out-dir>..." >&2; exit 2; }
files=()
while read -r kind file sum url; do
  case "$kind" in
    font | text) ;;
    cjk) [ "${NOTO_CJK:-0}" = 1 ] || { for out in "$@"; do rm -f "$out/$file"; done; continue; } ;;
    *) continue ;;
  esac
  fetch "$file" "$url" || { echo "noto: cannot fetch $url"; exit 1; }
  echo "$sum  $DL/$file" | sha256sum -c --quiet - || { echo "noto: $file does not match the pinned sha256"; exit 1; }
  files+=("$DL/$file")
done < "$LOCK"
for out in "$@"; do
  mkdir -p "$out"
  cp "${files[@]}" "$out/"
  echo "noto: ${#files[@]} files, $(du -ch "${files[@]}" | tail -1 | cut -f1) -> $out"
done
