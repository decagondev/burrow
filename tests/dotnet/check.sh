# check.sh - .NET on Burrow (W48-S02, make dotnet-smoke): with the
# DOTNETDATA disk's SDK first in PATH and the host's NuGet feed (<feed>,
# tests/smoke/nuget-feed.py) as the only package source, dotnet --info
# names the musl runtime, tests/runtimes/dotnet.sh's list runs (new,
# build, run, Server GC, xunit through dotnet test, F#, a Kestrel request),
# checks/ is built and each of its checks runs (GC under Workstation,
# Server and non-concurrent settings, a FileSystemWatcher, child
# processes, caught faults, ICU's cultures, time zones, a mapped file, a
# named mutex across processes), and a program that fails fast has the
# runtime start createdump on it, whose core gdb opens when it is on
# PATH. Each program's lines must be the host's (<dir>/host/*.txt, which the Makefile makes by
# running this script on the host with a fifth argument, host). One
# "dn: <name> ok" line, or "dn: <name> FAIL ..." with the evidence, per
# check; "dn: checks done" last. Works in <work>, which it makes and
# empties, and must never write anywhere else.
# Usage: sh check.sh <dir> <work> <feed> <web-port> [host]
# Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S02).
D=$1 W=$2 FEED=$3 PORT=$4 MODE=${5:-}
rm -rf "$W" && mkdir -p "$W" && cd "$W" || exit 1
ok() { echo "dn: $1 ok"; }
bad() { echo "dn: $1 FAIL $2"; }

# same <name> <file>: <file> is the host's lines for <name>.
same() {
  if [ "$MODE" = host ]; then mkdir -p "$D/host" && cp "$2" "$D/host/$1.txt" && ok "$1"
  elif diff "$D/host/$1.txt" "$2" > "$1.diff"; then ok "$1"
  else bad "$1" "differs from the host:"; cat "$1.diff"; fi
}

dotnet --info > info-raw.txt 2>&1
grep -E '^ *(RID|Version): ' info-raw.txt | sed 's/^ *//' | sort -u > info.txt
same info info.txt

sh "$D/dotnet.sh" "$D/census" "$W/list" "" "$FEED" "$PORT" > list.txt 2>&1
same list list.txt

cp -R "$D/checks" "$W/checks" && cp "$W/list/nuget.config" "$W/checks/"
if dotnet build "$W/checks" -c Release -nologo -v q > build.txt 2>&1; then ok build
else bad build "exit $?"; tail -20 build.txt; fi
C="$W/checks/bin/Release/net10.0/checks.dll"

dotnet "$C" gc > gc-workstation.txt 2>&1
same gc-workstation gc-workstation.txt
DOTNET_gcServer=1 dotnet "$C" gc > gc-server.txt 2>&1
# .NET falls back to workstation GC on one CPU, as on Linux: there the host's
# "server True" is "server False" (make dotnet-smoke SMP=1).
if [ "$MODE" != host ] && [ "$(nproc)" = 1 ] && grep -qx 'gc: server False' gc-server.txt; then
  sed -i 's/^gc: server False$/gc: server True/' gc-server.txt
  echo "dn: gc-server one CPU: workstation GC, as on Linux"
fi
same gc-server gc-server.txt
DOTNET_gcConcurrent=0 dotnet "$C" gc > gc-nonconcurrent.txt 2>&1
same gc-nonconcurrent gc-nonconcurrent.txt
for c in nre culture tz proc; do
  dotnet "$C" $c > $c.txt 2>&1
  same $c $c.txt
done
dotnet "$C" watch "$W/watched" > watch.txt 2>&1
same watch watch.txt
dotnet "$C" mmap "$W/mapped" > mmap.txt 2>&1
same mmap mmap.txt
dotnet "$C" mutex > mutex.txt 2>&1
same mutex mutex.txt

# A crash with DOTNET_DbgEnableMiniDump: the runtime starts createdump (its
# own, beside libcoreclr.so), lets it trace the crashing process
# (PR_SET_PTRACER, which Linux's Yama wants), and createdump reads
# /proc/<pid>/mem into an ELF core; gdb, when there, must open it.
mkdir -p "$W/dumps"
DOTNET_DbgEnableMiniDump=1 DOTNET_DbgMiniDumpType=2 DOTNET_DbgMiniDumpName="$W/dumps/core.%p" \
  dotnet "$C" crash > crash.txt 2>&1
core=$(ls "$W"/dumps/core.* 2>/dev/null | head -1)
if [ -n "$core" ] && [ -s "$core" ]; then ok createdump
else bad createdump "no core"; cat crash.txt; fi
if command -v gdb > /dev/null; then
  env -u LD_LIBRARY_PATH gdb -batch -ex 'info threads' "$(command -v dotnet)" "$core" > gdb.txt 2>&1
  if grep -qE 'Thread|LWP' gdb.txt; then ok gdb-core
  else bad gdb-core "no threads"; tail -20 gdb.txt; fi
fi
echo "dn: checks done"
