# check.sh - the M44 demo on Burrow (W44-S06, make runtime-groundwork-smoke):
# rtpatterns and rtmemory print the host's lines (<dir>/*-host.txt, made
# by the Makefile on the host), the trimmed JDK on the JAVAMIN disk says
# its version (with class-data sharing) and runs Hello with the JIT and with -Xint, each line the
# host's, and Hoard, run out of heap with -XX:+CrashOnOutOfMemoryError,
# aborts with hs_err and a core that gdb opens: SIGABRT, raise() and the
# JVM's threads. One "jx: <name> ok" line, or "jx: <name> FAIL ..." with
# the evidence, per check; "jx: checks done" last. It works in <work>,
# which it makes and empties, and must never write anywhere else.
# Usage: sh check.sh <dir> <java-home> <gdb> <work>
# Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S06).
D=$1 J=$2 G=$3 W=$4
rm -rf "$W" && mkdir -p "$W" && cd "$W" || exit 1
ok() { echo "jx: $1 ok"; }
bad() { echo "jx: $1 FAIL $2"; }

# same <name> <file>: <file> is the host's lines for <name>.
same() {
  if diff "$D/$1-host.txt" "$2" > "$1.diff"; then ok "$1"
  else bad "$1" "differs from the host:"; cat "$1.diff"; fi
}

"$D/rtpatterns" "$W" > rtpatterns.txt 2>&1
same rtpatterns rtpatterns.txt
"$D/rtmemory" > rtmemory.txt 2>&1
same rtmemory rtmemory.txt

"$J/bin/java" -version > version.txt 2>&1
cat version.txt
head -1 version.txt > version1.txt
same version version1.txt
if grep -q 'mixed mode, sharing' version.txt; then ok sharing
else bad sharing "no class-data sharing"; fi

"$J/bin/java" -cp "$D" Hello > hello.txt 2>&1
cat hello.txt
same hello hello.txt
"$J/bin/java" -Xint -cp "$D" Hello > hello-xint.txt 2>&1
same hello-xint hello-xint.txt

ulimit -c unlimited
"$J/bin/java" -Xmx32m -XX:+CrashOnOutOfMemoryError -cp "$D" Hoard > hoard.txt 2>&1
status=$?
core=$(ls core 2>/dev/null)
errlog=$(ls hs_err_pid*.log 2>/dev/null | head -1)
if [ "$status" = 134 ] && [ "$core" = core ] && [ -n "$errlog" ] &&
  grep -q 'Aborting due to java.lang.OutOfMemoryError' hoard.txt; then ok crash
else bad crash "status $status core '$core' log '$errlog'"; cat hoard.txt; fi

"$G" -batch -ex bt -ex 'info threads' "$J/bin/java" core > gdb.out 2>&1
lwps=$(grep -cE '^[* ] +[0-9]+ +LWP ' gdb.out)
if grep -q 'signal SIGABRT' gdb.out && grep -q 'in raise ()' gdb.out && [ "$lwps" -ge 10 ]; then
  ok "gdb (threads $lwps)"
else bad gdb "threads $lwps"; cat gdb.out; fi
echo "jx: checks done"
