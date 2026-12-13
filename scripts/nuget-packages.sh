#!/usr/bin/env bash
# nuget-packages.sh - the NuGet packages W48's projects restore (S01): each
# template the census and the smokes use (dotnet new xunit, an F# console)
# made once on the host with the DOTNETDATA tree's SDK (make dotnet) and
# restored from nuget.org into a fresh packages folder, which NuGet fills
# checking each package's signature and hash; then every .nupkg is
# collected, flat, into $DOTNET_CACHE/feed; W48-S08: then the repository's
# own projects in PROJECTS (Avalonia's demo) are restored the same way and
# their packages added to the feed (feed/.projects names those done). The lot must match
# tests/dotnet/nuget.sha256 (written when it does not exist yet: the pin).
# tests/smoke/nuget-feed.py serves the folder to the census and to Burrow
# as their only source. Never writes outside $DOTNET_CACHE and a temporary
# work directory.
# Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S01).
#
# Usage: scripts/nuget-packages.sh <dotnet-root> <gcc-root>
set -euo pipefail
DR="$(cd "${1:?usage: nuget-packages.sh <dotnet-root> <gcc-root>}" && pwd -P)"
GCC_ROOT="${2:?usage}"
HERE="$(cd "$(dirname "$0")/.." && pwd)"
CACHE="${DOTNET_CACHE:-$HOME/.cache/burrow-dotnet}"
PIN="$HERE/tests/dotnet/nuget.sha256"
[ -x "$DR/dotnet" ] || { echo "nuget-packages: no $DR/dotnet (make dotnet)"; exit 1; }
[ -e /lib/ld-musl-x86_64.so.1 ] || { echo "nuget-packages: no musl loader on the host (musl-tools)"; exit 1; }

# The templates whose packages the feed holds: <template> <language>.
TEMPLATES="xunit C#
console F#"

# The repository's projects whose packages the feed holds too (W48-S08).
PROJECTS="tests/dotnet/avalonia"

work="$(mktemp -d /tmp/burrow-nuget.XXXXXX)"
trap 'rm -rf "$work"' EXIT
dn() {
    env -i PATH="$DR:/usr/bin:/bin" HOME="$work/home" TMPDIR="$work" \
      LD_LIBRARY_PATH="$GCC_ROOT/lib64:$DR/lib" DOTNET_ROOT="$DR" \
      DOTNET_CLI_TELEMETRY_OPTOUT=1 DOTNET_NOLOGO=1 DOTNET_SKIP_FIRST_TIME_EXPERIENCE=1 \
      DOTNET_CLI_WORKLOAD_UPDATE_NOTIFY_DISABLE=1 NUGET_PACKAGES="$work/packages" "$DR/dotnet" "$@"
}
mkdir -p "$work/home"
cat > "$work/nuget.config" <<'XML'
<?xml version="1.0" encoding="utf-8"?>
<configuration><packageSources><clear />
<add key="nuget.org" value="https://api.nuget.org/v3/index.json" />
</packageSources></configuration>
XML
if [ ! -d "$CACHE/feed" ]; then
  n=0
  while read -r template lang; do
    n=$((n + 1))
    dn new "$template" -lang "$lang" -o "$work/p$n" -n "p$n" >/dev/null
    dn restore "$work/p$n" >/dev/null || { echo "nuget-packages: restoring $template ($lang) failed"; exit 1; }
    echo "nuget-packages: $template ($lang) restored"
  done <<< "$TEMPLATES"
  rm -rf "$CACHE/feed.part" && mkdir -p "$CACHE/feed.part"
  find "$work/packages" -name '*.nupkg' -exec cp {} "$CACHE/feed.part/" \;
  mv "$CACHE/feed.part" "$CACHE/feed"
fi
if [ "$(cat "$CACHE/feed/.projects" 2>/dev/null)" != "$PROJECTS" ]; then
  for proj in $PROJECTS; do
    d="$work/proj/$(basename "$proj")"
    mkdir -p "$d" && cp -R "$HERE/$proj/." "$d/" && cp "$work/nuget.config" "$d/"
    dn restore "$d" >/dev/null || { echo "nuget-packages: restoring $proj failed"; exit 1; }
    echo "nuget-packages: $proj restored"
  done
  find "$work/packages" -name '*.nupkg' -exec cp -n {} "$CACHE/feed/" \;
  echo "$PROJECTS" > "$CACHE/feed/.projects"
fi
sums="$(cd "$CACHE/feed" && find . -type f -name '*.nupkg' | LC_ALL=C sort | xargs sha256sum)"
if [ ! -f "$PIN" ]; then
  mkdir -p "$(dirname "$PIN")"
  echo "$sums" > "$PIN"
  echo "nuget-packages: pinned $(wc -l < "$PIN") packages in $PIN"
elif [ "$sums" != "$(cat "$PIN")" ]; then
  diff <(echo "$sums") "$PIN" | head -20
  echo "nuget-packages: $CACHE/feed differs from $PIN"; exit 1
fi
echo "nuget-packages: $(echo "$sums" | wc -l) packages, $(du -sh "$CACHE/feed" | cut -f1)"
