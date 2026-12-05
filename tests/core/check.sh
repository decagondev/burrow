# check.sh - core dumps on Burrow (W44-S05, make core-smoke): coretest's
# defaults (RLIMIT_CORE 0, core_pattern "core", coredump_filter 00000033),
# no core at the default limit, a core of three threads from a SIGSEGV with
# WCOREDUMP and CLD_DUMPED, its MADV_DONTDUMP page left out, gdb's
# backtraces and threads from it, a core of abort(), a core cut at
# RLIMIT_CORE, and coredump_filter written and inherited. One "cx: <name>
# ok" line, or "cx: <name> FAIL ..." with the evidence, per check; "cx:
# checks done" last. It runs in <work>, which it makes and empties, and
# leaves core.segv there for the host's gdb; it must never write anywhere
# else. Usage: sh check.sh <coretest> <gdb> <work>
T=$1 G=$2 W=$3
rm -rf "$W" && mkdir -p "$W" && cd "$W" || exit 1
ok() { echo "cx: $1 ok"; }
bad() { echo "cx: $1 FAIL $2"; }
big=0x40000000

out=$("$T" info)
echo "$out"
case "$out" in
*"limit soft 0 hard unlimited"*"core_pattern core"*"coredump_filter 00000033"*) ok defaults ;;
*) bad defaults "$out" ;;
esac

out=$("$T" run segv 0)
if [ "$out" = "ct: run segv limit 0 sig 11 core 0 code 2" ] && [ ! -e core ]; then ok nolimit
else bad nolimit "$out $(ls)"; fi

out=$("$T" run segv $big)
got=$("$T" inspect core)
mode=$(stat -c %a core 2>/dev/null)
if [ "$out" = "ct: run segv limit $big sig 11 core 1 code 3" ] &&
  [ "$got" = "ct: inspect core threads 3 sig 11 loads many kept 1 secret 0" ] && [ "$mode" = 600 ]; then ok segv
else bad segv "$out / $got / mode $mode"; fi
mv core core.segv

"$G" -batch -ex 'thread apply all bt' -ex 'info threads' "$T" core.segv > gdb.out 2>&1
lwps=$(grep -cE '^[* ] +[0-9]+ +LWP ' gdb.out)
if grep -q 'in crash_here (where=0x0)' gdb.out && grep -q 'in spinning_worker' gdb.out &&
  grep -q 'in main (argc=2' gdb.out && grep -q 'signal SIGSEGV' gdb.out && [ "$lwps" = 3 ]; then ok gdb
else bad gdb "threads $lwps"; cat gdb.out; fi

out=$("$T" run abort $big)
got=$("$T" inspect core)
if [ "$out" = "ct: run abort limit $big sig 6 core 1 code 3" ] && [ "$got" = "ct: inspect core threads 1 sig 6 loads many kept 0 secret 0" ]
then ok abort
else bad abort "$out / $got"; fi
rm -f core

out=$("$T" run segv 8192)
size=$(stat -c %s core 2>/dev/null)
if [ "$out" = "ct: run segv limit 8192 sig 11 core 1 code 3" ] && [ "$size" -gt 0 ] && [ "$size" -le 8192 ]; then ok limit
else bad limit "$out size $size"; fi
rm -f core

out=$(sh -c "echo 0x37 > /proc/self/coredump_filter; exec $T info" | grep coredump_filter)
if [ "$out" = "ct: /proc/self/coredump_filter 00000037" ]; then ok filter
else bad filter "$out"; fi

echo "cx: checks done"
