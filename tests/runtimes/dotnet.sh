#!/bin/sh
# dotnet.sh - W44-S02's .NET steps: dotnet new console makes a project
# (offline: a nuget.config with no sources), its Program.cs replaced by
# tests/runtimes/dotnet's, dotnet build, then dotnet run fetching <url>.
# dotnet is first in PATH and DOTNET_ROOT is set. Prints the program's
# lines and "dotnet: list done". Runs on the host for the census
# (tests/regression/census-runtimes.sh) and on Burrow from W46.
# Usage: dotnet.sh <tests/runtimes/dotnet> <work-dir> [url]
# Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S02).
set -e
src="$1"; work="$2"; url="$3"
mkdir -p "$work"
cat > "$work/nuget.config" <<'XML'
<?xml version="1.0" encoding="utf-8"?>
<configuration><packageSources><clear /></packageSources></configuration>
XML
dotnet new console -o "$work/app" -n census >/dev/null
echo "dotnet: new ok"
cp "$src/Program.cs" "$work/app/Program.cs"
dotnet build "$work/app" -c Release -nologo -v q >/dev/null
echo "dotnet: build ok"
dotnet run --project "$work/app" -c Release --no-build -- $url
echo "dotnet: version $(dotnet --version)"
echo "dotnet: list done"
