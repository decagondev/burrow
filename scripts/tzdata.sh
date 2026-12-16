#!/usr/bin/env bash
# tzdata.sh - IANA's time zone database (2026f, pinned by sha512), compiled
# by the host's zic into <out> as /usr/share/zoneinfo is on Linux (W50-S01:
# every ext2 root; W48-S01: DOTNETDATA's share/zoneinfo, which dotnet.sh
# makes through this script). "fat" files, which every reader takes (musl,
# Go, Python's zoneinfo, ICU). Never writes outside <out> and its cache.
# Docs: docs/04-plan/waves/WAVE-50-everyday-basics.md (S01).
#
# Usage: scripts/tzdata.sh <out>
set -euo pipefail
OUT="${1:?usage: tzdata.sh <out>}"
TZ_TAR=tzdata2026f.tar.gz
TZ_SHA512=26189803c8b3e903dcc467404e2feefb7d190cb1870249a23577ce31e9dcbf187e4704e0b45c8d1366d1c501bb5b53a2e80f8e2828b2163be15e532f6acab52d
DL="${DOTNET_CACHE:-$HOME/.cache/burrow-dotnet}/dl"   # the pin W48 first fetched
mkdir -p "$DL"
if [ ! -f "$DL/$TZ_TAR" ]; then
  curl -fsSL -o "$DL/$TZ_TAR.part" "https://data.iana.org/time-zones/releases/$TZ_TAR"
  mv "$DL/$TZ_TAR.part" "$DL/$TZ_TAR"
fi
echo "$TZ_SHA512  $DL/$TZ_TAR" | sha512sum -c --quiet - || { echo "tzdata: $TZ_TAR does not match the pinned hash"; exit 1; }
ZIC="$(command -v zic || echo /usr/sbin/zic)"
[ -x "$ZIC" ] || { echo "tzdata: no zic on the host (libc-bin)"; exit 1; }
tz="$(mktemp -d /tmp/burrow-tzdata.XXXXXX)"
trap 'rm -rf "$tz"' EXIT
tar -C "$tz" -xzf "$DL/$TZ_TAR"
rm -rf "$OUT" && mkdir -p "$OUT" && OUT="$(cd "$OUT" && pwd)"
(cd "$tz" && "$ZIC" -b fat -d "$OUT" africa antarctica asia australasia europe \
  northamerica southamerica etcetera backward factory)
cp "$tz/zone1970.tab" "$tz/iso3166.tab" "$OUT/"
echo "tzdata: $(find "$OUT" -type f | wc -l) zones in $OUT"
