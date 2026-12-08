#!/bin/sh
# run-jtreg.sh - OpenJDK's own tests from a list, on the host and on Burrow
# alike (W45-S01, S03, S04): jtreg runs on the JDK under test, once per
# test root (jdk, hotspot), each with its own native libraries from the
# test image, the JDK's ProblemList.txt files excluded as OpenJDK's CI does,
# the suite's lib (C++ runtime for the natives) in every test's
# LD_LIBRARY_PATH, and its results summed into <work>/results.txt: one
# "<test> <status>" line per test, which tests/java/compare.py reads.
# Burrow's uname names the system Burrow, so Java's os.name is "Burrow":
# jtreg and every test VM get -Dos.name=Linux, so `@requires os.family ==
# "linux"` selects the tests it selects on Linux and tests take their Linux
# paths (on the host it changes nothing). Every test's temporary files go
# to <work>/tmp (java.io.tmpdir, TMPDIR): on Burrow /tmp is memfs, whose
# files live whole in the kernel's memory up to 256 MiB (BUG-0040), and
# tests write 1-2 GiB there that the host's /tmp, on its disk, takes.
# java/awt and javax/swing run headless (W45-S08): -k:!headful, and
# java.awt.headless=true in every test VM (the host's WSLg sets DISPLAY).
# busybox ash on Burrow, so plain sh. Never writes outside <work>.
# Docs: docs/04-plan/waves/WAVE-45-java.md.
#
# Usage: run-jtreg.sh <jdk> <test-src> <test-image> <jtreg-dir> <work> <list> [concurrency [timeout-factor]]
set -eu
JDK=$1; SRC=$2; IMG=$3; JTREG=$4; WORK=$5; LIST=$6
CONC=${7:-4}; TF=${8:-4}
mkdir -p "$WORK/tmp"
: > "$WORK/results.txt"

# run_root <root> <native-dir>: every list entry under <root>/ in one jtreg run.
run_root() {
  root=$1; native=$2
  paths=$(grep -v '^#' "$LIST" | grep "^$root/" | sed "s#^#$SRC/#") || return 0
  [ -n "$paths" ] || return 0
  name=$(echo "$root" | sed 's#/.*##')
  excl=$SRC/$root/ProblemList.txt
  echo "jtreg: $name: $(echo "$paths" | wc -l) entries, -conc:$CONC"
  # jtreg's exit status is non-zero whenever a test fails; the results decide.
  "$JDK/bin/java" -Xmx512m -Dos.name=Linux -jar "$JTREG/lib/jtreg.jar" -jdk:"$JDK" \
    -w:"$WORK/$name/work" -r:"$WORK/$name/report" -a -k:'!headful' -ignore:quiet -agentvm \
    -conc:"$CONC" -timeoutFactor:"$TF" -retain:fail,error -report:executed \
    -nativepath:"$IMG/$native" -exclude:"$excl" -e:LD_LIBRARY_PATH="$IMG/../lib" \
    -vmoption:-Dos.name=Linux -vmoption:-Djava.awt.headless=true -vmoption:-Djava.io.tmpdir="$WORK/tmp" -e:TMPDIR="$WORK/tmp" \
    $paths > "$WORK/$name.log" 2>&1 || true
  tail -3 "$WORK/$name.log"
  sed -n 's/^\([^ ]*\) *\(Passed\|Failed\|Error\)\..*/\1 \2/p' \
    "$WORK/$name/report/text/summary.txt" | sed "s#^#$name/#" >> "$WORK/results.txt"
}

run_root jdk jdk/jtreg/native
run_root hotspot/jtreg hotspot/jtreg/native
echo "jtreg: $(grep -c ' Passed$' "$WORK/results.txt") passed, $(grep -vc ' Passed$' "$WORK/results.txt") not"
