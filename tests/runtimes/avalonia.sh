#!/bin/sh
# avalonia.sh - Avalonia's steps (W48-S08): dotnet (first in PATH) builds
# tests/dotnet/avalonia from <feed> (tests/smoke/nuget-feed.py serving the
# pinned packages, SkiaSharp's linux-musl-x64 natives among them), then
# runs it with --test on $DISPLAY: the window opens, the program clicks its
# Go button through XTest and reads the panel's pixel back, which must be
# the green Go paints. Lines "av: <step> <value>", then "avalonia: list
# done". AV_XLIB, if set, is where the X libraries are (the GTK stage on
# the host; Burrow's loader path names /opt/gtk/lib). Runs on the host's Xvfb for the census
# (tests/regression/census-runtimes.sh, make avalonia-census). Writes only
# in <work-dir>.
# Usage: avalonia.sh <tests/runtimes/avalonia> <work-dir> <feed-url>
# Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S08).
set -e
work="$2"; feed="$3"
src="$(dirname "$0")/../dotnet/avalonia"
rm -rf "$work" && mkdir -p "$work/src"
cp -R "$src/." "$work/src/"
cat > "$work/src/nuget.config" <<XML
<?xml version="1.0" encoding="utf-8"?>
<configuration><packageSources><clear /><add key="feed" value="$feed" allowInsecureConnections="true" /></packageSources></configuration>
XML
dotnet build "$work/src" -nologo -v q --disable-build-servers -o "$work/out" > "$work/build.txt" 2>&1 \
  || { cat "$work/build.txt"; exit 1; }
echo "av: built $(cd "$work/out" && ls libSkiaSharp.so libHarfBuzzSharp.so | tr "\n" " ")"
LD_LIBRARY_PATH="$LD_LIBRARY_PATH${AV_XLIB:+:$AV_XLIB}" dotnet "$work/out/avdemo.dll" --test > "$work/run.txt" 2>&1 || { cat "$work/run.txt"; exit 1; }
grep '^avdemo: ' "$work/run.txt" | sed 's/^avdemo: /av: /'
grep -q '^avdemo: pixel #2e8b57$' "$work/run.txt" || { cat "$work/run.txt"; echo "av: wrong pixel"; exit 1; }
echo "avalonia: list done"
