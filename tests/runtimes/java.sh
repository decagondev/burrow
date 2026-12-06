#!/bin/sh
# java.sh - the Java census's steps: javac compiles Census.java and
# Idle.java, java runs Census with the JIT, again with -Xint (W44-S02) and
# with ZGC, from a jar jar made, jshell evaluates two lines, and jcmd
# attaches to a waiting JVM (W45-S01). The JDK's bin is first in PATH.
# Prints the program's lines and "java: list done". Runs on the host for
# the census (tests/regression/census-runtimes.sh) and on Burrow.
# Usage: java.sh <tests/runtimes/java> <work-dir> [url]
# Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S02),
# docs/04-plan/waves/WAVE-45-java.md (S01).
set -e
src="$1"; work="$2"; url="$3"
mkdir -p "$work/classes"
javac -d "$work/classes" "$src/Census.java" "$src/Idle.java"
echo "java: javac ok"
java -cp "$work/classes" Census $url
java -Xint -cp "$work/classes" Census $url | sed 's/^java:/java -Xint:/'
java -XX:+UseZGC -cp "$work/classes" Census $url | sed 's/^java:/java zgc:/'
jar --create --file "$work/census.jar" --main-class Census -C "$work/classes" .
java -jar "$work/census.jar" $url | grep 'java: done' | sed 's/^java:/java jar:/'
printf 'int x = 6 * 7;\nSystem.out.println("jshell " + x);\n/exit\n' | jshell -q 2>&1 \
  | grep -o 'jshell 42' | sed 's/^/java: /'
rm -f "$work/idle.pid"
java -cp "$work/classes" Idle "$work/idle.pid" &
idle=$!
i=0
while [ ! -s "$work/idle.pid" ] && [ $i -lt 300 ]; do sleep 0.1; i=$((i + 1)); done
jcmd "$(cat "$work/idle.pid")" VM.version | grep -o '^JDK [0-9]*' | head -1 | sed 's/^/java: jcmd /'
kill $idle
wait $idle 2>/dev/null || true
java -version 2>&1 | head -1 | sed 's/^/java: version /'
echo "java: list done"
