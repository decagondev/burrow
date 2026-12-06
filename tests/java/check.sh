# check.sh - Java on Burrow (W45-S02, make java-smoke): with the JAVADATA
# disk's JDK first in PATH, javac compiles the census's programs and Gc,
# Census runs with the JIT, with C1 only and with -Xint, Gc under each
# collector (Serial, Parallel, G1, ZGC, Shenandoah), a jar runs, jshell
# evaluates, jps and jcmd find a waiting JVM (its perf data and the attach
# socket), SIGQUIT makes it print a thread dump, and jtreg runs
# smoke-list.txt from the JAVASUITE disk. Each program's lines must be the
# host's (<dir>/host/*.txt, which the Makefile makes by running this
# script on the host with a fourth argument, host). One
# "jv: <name> ok" line, or "jv: <name> FAIL ..." with the evidence, per
# check; "jv: checks done" last. Works in <work>, which it makes and
# empties, and must never write anywhere else.
# Usage: sh check.sh <dir> <suite> <work> [host]   (JAVA_HOME names the JDK)
# Docs: docs/04-plan/waves/WAVE-45-java.md (S02).
D=$1 S=$2 W=$3 MODE=${4:-}
rm -rf "$W" && mkdir -p "$W/classes" && cd "$W" || exit 1
ok() { echo "jv: $1 ok"; }
bad() { echo "jv: $1 FAIL $2"; }

# same <name> <file>: <file> is the host's lines for <name>.
same() {
  if [ "$MODE" = host ]; then mkdir -p "$D/host" && cp "$2" "$D/host/$1.txt" && ok "$1"
  elif diff "$D/host/$1.txt" "$2" > "$1.diff"; then ok "$1"
  else bad "$1" "differs from the host:"; cat "$1.diff"; fi
}

if javac -d classes "$D/Census.java" "$D/Idle.java" "$D/Gc.java" > javac.txt 2>&1; then ok javac
else bad javac "exit $?"; cat javac.txt; fi

java -cp classes Census > census.txt 2>&1
same census census.txt
java -XX:TieredStopAtLevel=1 -cp classes Census > census-c1.txt 2>&1
same census-c1 census-c1.txt
java -Xint -cp classes Census > census-xint.txt 2>&1
same census-xint census-xint.txt

for gc in Serial Parallel G1 Z Shenandoah; do
  java -Xmx128m -XX:+Use${gc}GC -cp classes Gc > gc-$gc.txt 2>&1
  same gc-$gc gc-$gc.txt
done

jar --create --file census.jar --main-class Census -C classes . && java -jar census.jar > jar.txt 2>&1
same jar jar.txt

printf 'int x = 6 * 7;\nSystem.out.println("jshell " + x);\n/exit\n' | jshell -q > jshell-raw.txt 2>&1
grep -o 'jshell 42' jshell-raw.txt > jshell.txt
same jshell jshell.txt

java -cp classes Idle "$W/idle.pid" > idle.txt 2>&1 &
idle=$!
i=0
while [ ! -s idle.pid ] && [ $i -lt 600 ]; do sleep 0.1; i=$((i + 1)); done
pid=$(cat idle.pid 2>/dev/null)
if jps -l > jps.txt 2>&1 && grep -q "^$pid Idle\$" jps.txt; then ok jps
else bad jps "pid '$pid' not listed"; cat jps.txt; fi
jcmd "$pid" VM.version > jcmd.txt 2>&1
if grep -q '^JDK 25' jcmd.txt; then ok jcmd
else bad jcmd "no version"; cat jcmd.txt; fi
jcmd "$pid" Thread.print > threads.txt 2>&1
if grep -q '^"main"' threads.txt; then ok jcmd-threads
else bad jcmd-threads "no main thread"; head -20 threads.txt; fi
kill -QUIT "$pid"
i=0
while ! grep -q 'Full thread dump' idle.txt && [ $i -lt 100 ]; do sleep 0.1; i=$((i + 1)); done
if grep -q 'Full thread dump' idle.txt; then ok sigquit
else bad sigquit "no thread dump"; cat idle.txt; fi
kill "$idle"
wait "$idle" 2>/dev/null

sh "$D/run-jtreg.sh" "$JAVA_HOME" "$S/test" "$S/image" "$S/jtreg" "$W/jtreg" "$D/smoke-list.txt" 2 4 > jtreg-run.txt 2>&1
LC_ALL=C sort "$W/jtreg/results.txt" > jtreg.txt
same jtreg jtreg.txt
echo "jv: checks done"
