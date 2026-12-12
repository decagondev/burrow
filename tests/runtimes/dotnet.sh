#!/bin/sh
# dotnet.sh - W44-S02's .NET steps: dotnet new console makes a project, its
# Program.cs replaced by tests/runtimes/dotnet's, dotnet build, then dotnet
# run fetching <url>. Offline (a nuget.config with no sources) unless a
# NuGet feed is given; W48-S01, with <feed> (tests/smoke/nuget-feed.py's
# service index, the only source): the same program under Server GC,
# dotnet new xunit and dotnet test (vstest's host over loopback sockets),
# an F# console project built and run, and dotnet new web serving one
# request on 127.0.0.1:<web-port>. dotnet is first in PATH and DOTNET_ROOT
# is set. Prints the programs' lines and "dotnet: list done". Runs on the
# host for the census (tests/regression/census-runtimes.sh) and on Burrow
# (W48-S02).
# Usage: dotnet.sh <tests/runtimes/dotnet> <work-dir> [url [feed web-port]]
# Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S02),
# docs/04-plan/waves/WAVE-48-dotnet.md (S01).
set -e
src="$1"; work="$2"; url="$3"; feed="$4"; port="$5"
mkdir -p "$work"
# quiet <name> <command...>: runs a step with its output kept, shown if it fails.
quiet() {
  n="$1"; shift
  "$@" > "$work/$n.log" 2>&1 || { echo "dotnet: $n FAIL"; cat "$work/$n.log"; exit 1; }
}
{
  echo '<?xml version="1.0" encoding="utf-8"?>'
  echo '<configuration><packageSources><clear />'
  [ -n "$feed" ] && echo "<add key=\"burrow\" value=\"$feed\" allowInsecureConnections=\"true\" />"
  echo '</packageSources></configuration>'
} > "$work/nuget.config"
dotnet new console -o "$work/app" -n census >/dev/null
echo "dotnet: new ok"
cp "$src/Program.cs" "$work/app/Program.cs"
dotnet build "$work/app" -c Release -nologo -v q > "$work/build.log" 2>&1 \
  || { echo "dotnet: build FAIL"; cat "$work/build.log"; exit 1; }
echo "dotnet: build ok"
dotnet run --project "$work/app" -c Release --no-build -- $url
echo "dotnet: version $(dotnet --version)"
if [ -n "$feed" ]; then
  DOTNET_gcServer=1 dotnet run --project "$work/app" -c Release --no-build | sed 's/^dotnet: /dotnet: server gc: /'
  quiet new-xunit dotnet new xunit -o "$work/tests" -n censustests
  quiet test dotnet test "$work/tests" -nologo -v q
  echo "dotnet: test ok"
  quiet new-fsharp dotnet new console -lang 'F#' -o "$work/fs" -n censusfs
  echo "dotnet: fsharp $(dotnet run --project "$work/fs")"
  quiet new-web dotnet new web -o "$work/web" -n censusweb
  quiet build-web dotnet build "$work/web" -c Release -nologo -v q
  ASPNETCORE_URLS="http://127.0.0.1:$port" dotnet "$work/web/bin/Release/net10.0/censusweb.dll" > "$work/web.log" 2>&1 &
  web=$!
  body=""
  for _ in $(seq 600); do # up to 5 min: slow under the census's strace
    # The host's curl is glibc's: not with the census's musl library path.
    if command -v curl >/dev/null; then body=$(env -u LD_LIBRARY_PATH curl -fs "http://127.0.0.1:$port/" || true)
    else body=$(wget -qO- "http://127.0.0.1:$port/" 2>/dev/null || true); fi
    [ -n "$body" ] && break
    sleep 0.5
  done
  kill $web; wait $web 2>/dev/null || true
  [ -n "$body" ] || { cat "$work/web.log"; echo "dotnet: web FAIL"; exit 1; }
  echo "dotnet: web $body"
fi
echo "dotnet: list done"
