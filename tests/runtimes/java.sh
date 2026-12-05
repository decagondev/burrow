#!/bin/sh
# java.sh - W44-S02's Java steps: javac compiles Census.java, java runs it
# with the JIT and again with -Xint, fetching <url>. The JDK's bin is first
# in PATH. Prints the program's lines and "java: list done". Runs on the
# host for the census (tests/regression/census-runtimes.sh) and on Burrow
# from W45. Usage: java.sh <tests/runtimes/java> <work-dir> [url]
# Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S02).
set -e
src="$1"; work="$2"; url="$3"
mkdir -p "$work/classes"
javac -d "$work/classes" "$src/Census.java"
echo "java: javac ok"
java -cp "$work/classes" Census $url
java -Xint -cp "$work/classes" Census $url | sed 's/^java:/java -Xint:/'
java -version 2>&1 | head -1 | sed 's/^/java: version /'
echo "java: list done"
