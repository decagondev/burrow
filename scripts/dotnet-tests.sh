#!/usr/bin/env bash
# dotnet-tests.sh - dotnet/runtime's library tests for the SDK W48 runs
# (S03): the runtime's source at the commit that built the SDK's runtime
# 10.0.15 (its shared/Microsoft.NETCore.App/10.0.15/.version names a commit
# of dotnet/dotnet, the repository .NET 10 is built from; its src/runtime is
# dotnet/runtime), fetched once by that commit; CoreCLR and the libraries
# built for linux-musl-x64 in Microsoft's own musl build container (pinned
# by digest; the host has no clang), then each test project of
# tests/dotnet/test-list.txt with ArchiveTests, which puts xunit's console
# runner and RunTests.sh beside the test (TargetOS=linux with
# __PortableTargetOS=linux-musl, as build.sh -os linux-musl passes them: the
# libraries know no TargetOS linux-musl). NuGet's audit is off: advisories
# published after the commit name build-time tools, and the build treats
# warnings as errors. Each test's Unix folder is copied to
# $DOTNET_CACHE/suite/<project>/, and suite/projects.txt names each
# "<project> <part>" in the list's order; <out> links to the suite;
# tests/dotnet/run-tests.sh runs them on the pinned SDK's runtime, on the
# host and on Burrow. Never writes outside $DOTNET_CACHE and <out>.
# Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S03).
#
# Usage: scripts/dotnet-tests.sh <list> <out-link>
set -euo pipefail
LIST="${1:?usage: dotnet-tests.sh <list> <out-link>}"
OUT="${2:?usage: dotnet-tests.sh <list> <out-link>}"
CACHE="${DOTNET_CACHE:-$HOME/.cache/burrow-dotnet}"
COMMIT=8e0f8ed2312954727f8919d7d1c2f78b483b4ee7 # runtime 10.0.15's .version
IMAGE=mcr.microsoft.com/dotnet-buildtools/prereqs@sha256:fadbf42439c92996897d9fe25183ca9f60c1838735174874bc8d724c00161a1e
VMR="$CACHE/vmr-src"
RT="$VMR/src/runtime"
SUITE="$CACHE/suite"
PROPS="-c Release /p:TargetOS=linux /p:TargetArchitecture=x64 /p:NuGetAudit=false"

# The source, by commit (git checks every object against it).
if [ "$(git -C "$VMR" rev-parse HEAD 2>/dev/null)" != "$COMMIT" ]; then
  echo "dotnet-tests: fetching dotnet/dotnet at $COMMIT"
  rm -rf "$VMR" && mkdir -p "$VMR"
  git -C "$VMR" init -q
  git -C "$VMR" fetch -q --depth 1 https://github.com/dotnet/dotnet.git "$COMMIT"
  git -C "$VMR" checkout -q FETCH_HEAD
fi

# incontainer <command...>: runs in the runtime's tree in the build container.
incontainer() {
  mkdir -p "$RT/.home"
  docker run --rm -v "$RT":/runtime -w /runtime -e ROOTFS_DIR=/crossrootfs/x64 \
    -e HOME=/runtime/.home -e __PortableTargetOS=linux-musl --user "$(id -u):$(id -g)" "$IMAGE" "$@"
}

if [ ! -x "$RT/artifacts/bin/testhost/net10.0-linux-Release-x64/dotnet" ]; then
  echo "dotnet-tests: building CoreCLR and the libraries (~20 min)"
  incontainer ./build.sh clr+libs -os linux-musl -arch x64 -c Release --cross /p:NuGetAudit=false \
    > "$CACHE/build-clr-libs.log" 2>&1 \
    || { tail -30 "$CACHE/build-clr-libs.log"; echo "dotnet-tests: build FAIL ($CACHE/build-clr-libs.log)"; exit 1; }
fi

# tfm <dir>: the one framework of a test project this suite runs: its
# Linux build, else its Unix one, else the plain one (each framework a
# project builds zips to the same file, so only one is built).
tfm() {
  local proj
  proj=$(ls "$RT/src/libraries/$1"/*.Tests.csproj)
  for os in linux unix; do
    grep -q "(NetCoreAppCurrent)-$os[;<]" "$proj" && { echo "net10.0-$os"; return; }
  done
  echo net10.0
}

# The release's sockets tests name main's PlatformDetection.IsMultithreadingSupported,
# which is IsThreadingSupported in 10.0 (a backported test): the one fix-up.
sed -i 's/PlatformDetection.IsMultithreadingSupported/PlatformDetection.IsThreadingSupported/' \
  "$RT/src/libraries/System.Net.Sockets/tests/FunctionalTests/ReceiveFrom.cs"

# The list's projects, built in one container, then gathered.
dirs=$(grep -v '^#' "$LIST" | awk 'NF { print $1 }')
{
  echo "set -e"
  for d in $dirs; do
    echo "echo 'dotnet-tests: $d'"
    echo "./dotnet.sh build src/libraries/$d -f $(tfm "$d") $PROPS /p:ArchiveTests=true \\"
    echo "  /p:TestArchiveTestsDir=/runtime/artifacts/helix/tests -v q -nologo"
  done
} > "$RT/.home/build-tests.sh"
echo "dotnet-tests: building $(echo "$dirs" | wc -w) test projects"
incontainer bash /runtime/.home/build-tests.sh > "$CACHE/build-tests.log" 2>&1 \
  || { tail -30 "$CACHE/build-tests.log"; echo "dotnet-tests: test build FAIL ($CACHE/build-tests.log)"; exit 1; }
rm -rf "$SUITE" && mkdir -p "$SUITE"
for d in $dirs; do
  proj=$(basename "$(ls "$RT/src/libraries/$d"/*.Tests.csproj)" .csproj)
  bin="$RT/artifacts/bin/$proj/Release/$(tfm "$d")"
  [ -f "$bin/RunTests.sh" ] || { echo "dotnet-tests: no run script in $bin"; exit 1; }
  cp -a "$bin" "$SUITE/$proj"
  echo "$proj $(awk -v d="$d" '$1 == d { print $2 }' "$LIST")" >> "$SUITE/projects.txt"
done
ln -sfn "$SUITE" "$OUT"
echo "dotnet-tests: $(ls "$SUITE" | wc -l) test folders, $(du -sh "$SUITE" | cut -f1), in $OUT"
