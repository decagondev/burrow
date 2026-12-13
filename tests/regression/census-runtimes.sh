#!/usr/bin/env bash
# census-runtimes.sh - W44-S02: which system calls do a JVM, .NET and
# Rust's toolchain make? Runs tests/runtimes/java.sh, dotnet.sh and rust.sh
# on the host under strace -f, each with its runtime from
# build/runtimes-root (make runtimes: Temurin JDK 25 for musl, the .NET 10
# SDK for linux-musl-x64, Rust stable's musl host tools) first in PATH,
# through /lib/ld-musl-x86_64.so.1 with W30's musl libstdc++ and libgcc_s
# and make runtimes' shared OpenSSL (.NET's SDK aborts without libssl),
# and a python3 http.server on the loopback for the programs' fetches.
# W45-S07: when build/java-root's JDK has AWT's X11 library
# (scripts/java-xawt.sh) and the host has Xvfb, the Java list runs that JDK
# on an Xvfb of its own with the GTK stage's X libraries, and its Swing
# window is counted too. W48-S01: when make dotnet and make nuget-packages
# have run, the .NET list runs build/dotnet-root's SDK (the DOTNETDATA
# tree: ICU, not invariant mode) with tests/smoke/nuget-feed.py serving
# the pinned packages on the loopback, and dotnet.sh's feed steps.
# W48-S07: when that tree has PowerShell (powershell/pwsh, self-contained),
# tests/runtimes/pwsh.sh's steps are counted too (census-pwsh.txt).
# W48-S08: with the feed and the GTK stage's X libraries, tests/runtimes/
# avalonia.sh builds Avalonia's demo and clicks it on an Xvfb of its own
# (census-avalonia.txt). CENSUS_ONLY=<name> runs that one list (make
# avalonia-census).
# Counts only the runtime's own processes (every program under its tree,
# and the programs it builds in the work directory: the .NET apphost, the
# Rust binaries and tests; census-own.py leaves the host's shell, the
# cross linker and the server out) and compares the names with
# tests/regression/census-java.txt, census-dotnet.txt, census-rust.txt
# (and census-pwsh.txt):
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
SRV="" XVFB="" FEED="" AXVFB=""
trap '[ -n "$SRV" ] && kill $SRV 2>/dev/null; [ -n "$AXVFB" ] && kill $AXVFB 2>/dev/null; [ -n "$XVFB" ] && kill $XVFB 2>/dev/null; [ -n "$FEED" ] && kill $FEED 2>/dev/null; chmod -R u+w "$WORK"; rm -rf "$WORK"' EXIT
JR="$R" JDISPLAY="" JLIB=""   # the Java list's JDK, display and X libraries (W45-S07)
GTKLIB="${GTK_CACHE:-$HOME/.cache/burrow-gtk}/gtk-stage/opt/gtk/lib"
ONLY="${CENSUS_ONLY:-}"
want() { [ -z "$ONLY" ] || [ "$ONLY" = "$1" ]; }
if [ -f "$B/java-root/jdk/lib/libawt_xawt.so" ] && command -v Xvfb >/dev/null && [ -d "$GTKLIB" ]; then
  JR="$(readlink -f "$B/java-root")" JLIB="$GTKLIB"
  JDISPLAY=:57   # a fixed number, as census-gtk.sh's :59 (-displayfd finds no socket under WSL)
  Xvfb $JDISPLAY -screen 0 1024x768x24 -nolisten tcp > "$WORK/xvfb.log" 2>&1 & XVFB=$!
  for _ in $(seq 50); do [ -S /tmp/.X11-unix/X57 ] && break; sleep 0.1; done
fi

mkdir -p "$WORK/www" && echo "hello from the census" > "$WORK/www/hello.txt"
PORT=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])')
python3 -m http.server -b 127.0.0.1 -d "$WORK/www" "$PORT" >/dev/null 2>&1 & SRV=$!
for _ in $(seq 50); do curl -fs "http://127.0.0.1:$PORT/hello.txt" >/dev/null && break; sleep 0.1; done

# The .NET list's tree, feed and globalization (W48-S01).
DR="$R/dotnet" DFEED="" DWEB="" DINV=1 DLIB=""
NUGET_FEED="${DOTNET_CACHE:-$HOME/.cache/burrow-dotnet}/feed"
if [ -x "$B/dotnet-root/dotnet" ] && [ -d "$NUGET_FEED" ]; then
  DR="$(readlink -f "$B/dotnet-root")" DINV="" DLIB="$DR/lib"
  FPORT=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])')
  DWEB=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])')
  python3 tests/smoke/nuget-feed.py "$FPORT" "$NUGET_FEED" "http://127.0.0.1:$FPORT" 2>"$WORK/feed.log" & FEED=$!
  for _ in $(seq 50); do curl -fs "http://127.0.0.1:$FPORT/v3/index.json" >/dev/null && break; sleep 0.1; done
  DFEED="http://127.0.0.1:$FPORT/v3/index.json"
fi

# run <name> <PATH-dir> <script> <arg>...: one runtime's list under strace,
# with a clean environment pointing only at its tree.
run() {
  local name=$1 bin=$2 script=$3 display="" xlib="" fclib="" fcfile=""
  shift 3
  [ "$name" = java ] && display="$JDISPLAY" xlib="$JLIB"
  [ "$name" = avalonia ] && display="$ADISPLAY" fclib="$GTKLIB" fcfile="$GTKLIB/../etc/fonts/fonts.conf"
  mkdir -p "$WORK/home-$name"
  env -i PATH="$bin:/usr/bin:/bin" HOME="$WORK/home-$name" TMPDIR="$WORK/tmp" DISPLAY="$display" JAVA_XLIB="$xlib" \
    LD_LIBRARY_PATH="$GCC_ROOT/lib64:$R/lib${DLIB:+:$DLIB}" AV_XLIB="$fclib" ${fcfile:+FONTCONFIG_FILE=$fcfile} \
    DOTNET_ROOT="$DR" OPENSSL_MODULES="${DLIB:-$R/lib}/ossl-modules" DOTNET_CLI_TELEMETRY_OPTOUT=1 DOTNET_NOLOGO=1 \
    DOTNET_SKIP_FIRST_TIME_EXPERIENCE=1 DOTNET_CLI_WORKLOAD_UPDATE_NOTIFY_DISABLE=1 \
    POWERSHELL_TELEMETRY_OPTOUT=1 POWERSHELL_UPDATECHECK=Off \
    ${DINV:+DOTNET_SYSTEM_GLOBALIZATION_INVARIANT=1} DOTNET_GENERATE_ASPNET_CERTIFICATE=false \
    NUGET_PACKAGES="$WORK/nuget" CARGO_HOME="$WORK/cargo" \
    CARGO_TARGET_X86_64_UNKNOWN_LINUX_MUSL_LINKER="$CROSS" \
    strace -f -qq -o "$B/census-$name.strace" sh "$script" "tests/runtimes/$name" "$WORK/$name" "$@" \
    > "$B/census-$name.out" 2>&1 \
    || { echo "RUNTIMES CENSUS FAIL: $script failed on the host:"; tail -30 "$B/census-$name.out"; exit 1; }
  cat "$B/census-$name.out"
  grep -q "^$name: list done\$" "$B/census-$name.out" || { echo "RUNTIMES CENSUS FAIL: $name's list did not finish"; exit 1; }
}
mkdir -p "$WORK/tmp"
NAMES=""
want java && { run java "$JR/jdk/bin" tests/runtimes/java.sh "http://127.0.0.1:$PORT/hello.txt"; NAMES="$NAMES java"; }
want dotnet && { run dotnet "$DR" tests/runtimes/dotnet.sh "http://127.0.0.1:$PORT/hello.txt" $DFEED $DWEB; NAMES="$NAMES dotnet"; }
want rust && { run rust "$R/rust/bin" tests/runtimes/rust.sh "127.0.0.1:$PORT"; NAMES="$NAMES rust"; }
if want pwsh && [ -x "$DR/powershell/pwsh" ]; then   # W48-S07
  run pwsh "$DR/powershell" tests/runtimes/pwsh.sh "http://127.0.0.1:$PORT/hello.txt"
  NAMES="$NAMES pwsh"
fi
ADISPLAY=:58   # W48-S08: Avalonia's own display
if want avalonia && [ -n "$DFEED" ] && [ -f "$GTKLIB/libICE.so.6" ] && command -v Xvfb >/dev/null; then
  Xvfb $ADISPLAY -screen 0 1024x768x24 -nolisten tcp > "$WORK/xvfb-av.log" 2>&1 & AXVFB=$!
  for _ in $(seq 50); do [ -S /tmp/.X11-unix/X58 ] && break; sleep 0.1; done
  run avalonia "$DR" tests/runtimes/avalonia.sh "$DFEED"
  kill $AXVFB; AXVFB=""
  NAMES="$NAMES avalonia"
fi
[ -n "$NAMES" ] || { echo "RUNTIMES CENSUS SKIP (nothing to run for CENSUS_ONLY=$ONLY)"; exit 0; }

fail=0
for name in $NAMES; do
  expect="tests/regression/census-$name.txt"
  own="$R/"; [ "$name" = java ] && own="$JR/"
  case $name in dotnet|pwsh|avalonia) own="$DR/";; esac
  { python3 tests/regression/census-own.py "$B/census-$name.strace" "$own"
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
echo "RUNTIMES CENSUS PASS (kernel/proc's TestCensusJava, Dotnet, Rust, Pwsh and Avalonia check each is served)"
