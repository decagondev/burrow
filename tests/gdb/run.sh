# run.sh - build tests/gdb's programs and debug them with its scripts
# (W35-S06): threads.c and crash.c are copied into <work> and built there
# -g -O0 -static by <gcc> (so the debug information names them by their own
# names wherever they are), then gdb runs threads.gdb and crash.gdb, and
# attach.gdb with -p on a running "crash spin". Every line gdb prints comes
# out as "gd:<script>: <line>"; "gd: ran" ends it. Run on the host
# (make gdb-smoke's expected lines, with the same gdb and a GCC 14 for musl)
# and on Burrow (with Burrow's GCC); tests/gdb/compare.py wants the two the
# same but for addresses and ids. It must never write outside <work>, which
# it makes and empties.
# Usage: sh run.sh <gcc> <gdb> <tests-dir> <work>
CC=$1 G=$2 T=$3 W=$4
rm -rf "$W" && mkdir -p "$W" && cd "$W" || exit 1
cp "$T/threads.c" "$T/crash.c" .
"$CC" -g -O0 -static -pthread -o threads threads.c || echo "gd: FAIL building threads"
"$CC" -g -O0 -static -o crash crash.c || echo "gd: FAIL building crash"
run() { # <script> <gdb arguments...>
  s=$1
  shift
  "$G" -nx -batch -iex 'set startup-with-shell off' -x "$T/$s.gdb" "$@" < /dev/null 2>&1 | sed "s/^/gd:$s: /"
}
run threads ./threads
run crash ./crash
./crash spin 60 > spin.out &
victim=$!
sleep 1
run attach -p $victim
wait $victim
sed "s/^/gd:attach: /" spin.out
echo "gd: ran"
