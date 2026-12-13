#!/bin/sh
# run-tests.sh - dotnet/runtime's library tests, on the host and on Burrow
# alike (W48-S03..S05): each test folder named in the suite's projects.txt
# (scripts/dotnet-tests.sh: "<project> <part>" in tests/dotnet/test-list.txt's
# order) runs through xunit's console runner on the dotnet in <dotnet-root>
# as its RunTests.sh would, without the traits the runtime's CI leaves out
# (IgnoreForCI, OuterLoop, failing), from its own folder (tests read data
# files beside them), under a time limit. <conc> workers each take every
# <conc>-th project; <part> is a part of the list or one project's name. Writes <work>/<project>.xml (xunit's results),
# <work>/<project>.log (its output) and a line per assembly to
# <work>/done.txt and the console: "dt: <project> exit <n>". Temporary
# files go to <work>/tmp. busybox ash on Burrow, so plain sh. Each test
# starts through sigdfl (tests/dotnet/sigdfl.c; $SIGDFL, else beside this
# script) with every signal at its default, as in the runtime's own CI
# (W48-S04: a background job's SIGINT and SIGQUIT are ignored, and .NET
# keeps them so).
# Never writes outside <work> (and the tests' own temporary files).
# Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S03).
#
# Usage: run-tests.sh <dotnet-root> <suite> <work> [conc [part [limit-s]]]
set -eu
DR=$1; SUITE=$2; WORK=$3
CONC=${4:-4}; PART=${5:-}; LIMIT=${6:-3600}
mkdir -p "$WORK/tmp"
: > "$WORK/done.txt"
SIGDFL=${SIGDFL:-$(dirname "$0")/sigdfl}
if [ -f "$SIGDFL" ]; then
  cp "$SIGDFL" "$WORK/sigdfl" && chmod 755 "$WORK/sigdfl" && SIGDFL=$WORK/sigdfl # a FAT disk keeps no modes
else
  echo "run-tests.sh: no sigdfl: SIGINT and SIGQUIT stay as inherited" >&2
  SIGDFL=
fi
export TMPDIR="$WORK/tmp" DOTNET_ROOT="$DR" DOTNET_CLI_TELEMETRY_OPTOUT=1 DOTNET_NOLOGO=1
projects=$(awk -v part="$PART" 'NF && (part == "" || $2 == part || $1 == part) { print $1 }' "$SUITE/projects.txt")

# one <project>: runs one assembly and notes how it ended.
one() {
  p=$1
  rc=0
  (cd "$SUITE/$p" && exec timeout "$LIMIT" $SIGDFL "$DR/dotnet" exec --runtimeconfig "$p.runtimeconfig.json" \
    --depsfile "$p.deps.json" xunit.console.dll "$p.dll" -xml "$WORK/$p.xml" -nologo -nocolor \
    -notrait category=IgnoreForCI -notrait category=OuterLoop -notrait category=failing) \
    > "$WORK/$p.log" 2>&1 < /dev/null || rc=$?
  echo "dt: $p exit $rc" | tee -a "$WORK/done.txt"
}

# worker <i>: the projects at positions i, i+conc, i+2*conc...
worker() {
  n=0
  for p in $projects; do
    [ $((n % CONC)) -eq "$1" ] && one "$p"
    n=$((n + 1))
  done
}

i=0
while [ "$i" -lt "$CONC" ]; do
  worker "$i" &
  i=$((i + 1))
done
wait
echo "dt: all done"
