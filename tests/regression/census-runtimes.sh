#!/usr/bin/env bash
# census-runtimes.sh - W44-S02: which system calls do a JVM, .NET and
# Rust's toolchain make? Runs tests/runtimes/java.sh, dotnet.sh and rust.sh
# on the host under strace -f, each with its runtime from
# build/runtimes-root (make runtimes: Temurin JDK 25 for musl, the .NET 10
# SDK for linux-musl-x64, Rust stable's musl host tools) first in PATH,
# through /lib/ld-musl-x86_64.so.1 with W30's musl libstdc++ and libgcc_s
# and make runtimes' shared OpenSSL (.NET's SDK aborts without libssl),
# and a python3 http.server on the loopback for the programs' fetches.
# Counts only the runtime's own processes (every program under its tree,
# and the programs it builds in the work directory: the .NET apphost, the
# Rust binaries and tests; census-own.py leaves the host's shell, the
# cross linker and the server out) and compares the names with
# tests/regression/census-java.txt, census-dotnet.txt, census-rust.txt:
#
#   new name   -> FAIL: add it to that file with its Linux number, and
#                 either implement it in kernel/proc or name the slice or
#                 wave that will (kernel/proc's TestCensusJava, Dotnet, Rust)
#   name gone  -> fine (reported, not a failure)
#
# Usage: tests/regression/census-runtimes.sh [build-dir]
# Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S02).
set -euo pipefail
B="$(cd "${1:-build}" && pwd)"
R="$(readlink -f "$B/runtimes-root")"   # dotnet starts its helpers by their real path
GCC_ROOT="${GCC_ROOT:-$HOME/.cache/burrow-gcc/root}"
CROSS="${GCC_CROSS:-$HOME/.cache/burrow-gcc/build/cross/bin/x86_64-linux-musl-gcc}"
command -v strace >/dev/null || { echo "RUNTIMES CENSUS FAIL: strace is not installed"; exit 1; }
[ -x "$R/jdk/bin/java" ] && [ -x "$R/dotnet/dotnet" ] && [ -x "$R/rust/bin/cargo" ] && [ -f "$R/lib/libssl.so.3" ] \
  || { echo "RUNTIMES CENSUS SKIP (make runtimes fetches them)"; exit 0; }
[ -e /lib/ld-musl-x86_64.so.1 ] || { echo "RUNTIMES CENSUS FAIL: no musl loader on the host (musl-tools)"; exit 1; }
[ -f "$GCC_ROOT/lib64/libstdc++.so.6" ] && [ -x "$CROSS" ] \
  || { echo "RUNTIMES CENSUS FAIL: no musl libstdc++ or cross GCC (make gcc)"; exit 1; }
WORK="$(mktemp -d /tmp/burrow-runtimes-census.XXXXXX)"
SRV=""
trap '[ -n "$SRV" ] && kill $SRV 2>/dev/null; chmod -R u+w "$WORK"; rm -rf "$WORK"' EXIT

mkdir -p "$WORK/www" && echo "hello from the census" > "$WORK/www/hello.txt"
PORT=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])')
python3 -m http.server -b 127.0.0.1 -d "$WORK/www" "$PORT" >/dev/null 2>&1 & SRV=$!
for _ in $(seq 50); do curl -fs "http://127.0.0.1:$PORT/hello.txt" >/dev/null && break; sleep 0.1; done

# run <name> <PATH-dir> <script> <arg>: one runtime's list under strace,
# with a clean environment pointing only at its tree.
run() {
  local name=$1 bin=$2 script=$3 arg=$4
  mkdir -p "$WORK/home-$name"
  env -i PATH="$bin:/usr/bin:/bin" HOME="$WORK/home-$name" TMPDIR="$WORK/tmp" \
    LD_LIBRARY_PATH="$GCC_ROOT/lib64:$R/lib" \
    DOTNET_ROOT="$R/dotnet" DOTNET_CLI_TELEMETRY_OPTOUT=1 DOTNET_NOLOGO=1 \
    DOTNET_SKIP_FIRST_TIME_EXPERIENCE=1 DOTNET_CLI_WORKLOAD_UPDATE_NOTIFY_DISABLE=1 \
    DOTNET_SYSTEM_GLOBALIZATION_INVARIANT=1 DOTNET_GENERATE_ASPNET_CERTIFICATE=false \
    NUGET_PACKAGES="$WORK/nuget" CARGO_HOME="$WORK/cargo" \
    CARGO_TARGET_X86_64_UNKNOWN_LINUX_MUSL_LINKER="$CROSS" \
    strace -f -qq -o "$B/census-$name.strace" sh "$script" "tests/runtimes/$name" "$WORK/$name" "$arg" \
    > "$B/census-$name.out" 2>&1 \
    || { echo "RUNTIMES CENSUS FAIL: $script failed on the host:"; tail -30 "$B/census-$name.out"; exit 1; }
  cat "$B/census-$name.out"
  grep -q "^$name: list done\$" "$B/census-$name.out" || { echo "RUNTIMES CENSUS FAIL: $name's list did not finish"; exit 1; }
}
mkdir -p "$WORK/tmp"
run java "$R/jdk/bin" tests/runtimes/java.sh "http://127.0.0.1:$PORT/hello.txt"
run dotnet "$R/dotnet" tests/runtimes/dotnet.sh "http://127.0.0.1:$PORT/hello.txt"
run rust "$R/rust/bin" tests/runtimes/rust.sh "127.0.0.1:$PORT"

fail=0
for name in java dotnet rust; do
  expect="tests/regression/census-$name.txt"
  { python3 tests/regression/census-own.py "$B/census-$name.strace" "$R/"
    python3 tests/regression/census-own.py "$B/census-$name.strace" "$WORK/$name/"; } | sort -u > "$B/census-$name.seen"
  { grep -v '^#' "$expect" 2>/dev/null || true; } | awk 'NF {print $1}' | sort -u > "$B/census-$name.expected"
  new=$(comm -23 "$B/census-$name.seen" "$B/census-$name.expected")
  gone=$(comm -13 "$B/census-$name.seen" "$B/census-$name.expected")
  if [ -n "$gone" ]; then echo "$name census: no longer used: $(echo $gone)"; fi
  if [ -n "$new" ]; then
    echo "RUNTIMES CENSUS FAIL: $name's new syscalls: $(echo $new)"
    echo "  add them to $expect with their numbers (and implement them or name the slice)"
    fail=1
  else
    echo "$name census: $(wc -l < "$B/census-$name.seen") syscalls"
  fi
done
[ $fail = 0 ] || exit 1
echo "RUNTIMES CENSUS PASS (kernel/proc's TestCensusJava, TestCensusDotnet and TestCensusRust check each is served)"
