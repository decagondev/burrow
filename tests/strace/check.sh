# check.sh - strace's own checks for make strace-smoke (W35-S04): strace -f
# of sh running a pipeline (every process traced, each exit seen), strace -c's
# summary of fixed (its counts are fixed's), strace -p attaching to a running
# fixed spin and detaching on SIGINT (the program runs on and finishes), and
# -e trace= with a name, a class and a negation, (W38-S02) --seccomp-bpf, and
# (BUG-0255) a set-uid program traced by its user.
# One "sx: <name> ok" line, or
# "sx: <name> FAIL ..." with the evidence, per check; "sx: checks done" last.
# Runs on Burrow and on the host alike (busybox or the host's tools). It runs
# in <work>, which it makes and empties, and must never write anywhere else.
# Usage: sh check.sh <strace> <fixed> <work>
S=$1 F=$2 W=$3
rm -rf "$W" && mkdir -p "$W" && cd "$W" || exit 1
ok() { echo "sx: $1 ok"; }
bad() { echo "sx: $1 FAIL $2"; }

# strace -f of a pipeline: sh forks a process for each command and execs two.
out=$("$S" -f -o pipe.tr sh -c 'echo one two | tr a-z A-Z | wc -c')
execs=$(grep -c ' execve(' pipe.tr)
exits=$(grep -c '+++ exited with 0 +++' pipe.tr)
pids=$(awk '{print $1}' pipe.tr | sort -u | wc -l)
if [ "$(echo $out)" = 8 ] && [ "$execs" -ge 3 ] && [ "$exits" -ge 3 ] && [ "$pids" -ge 3 ]; then ok pipeline
else bad pipeline "out=$out execs=$execs exits=$exits pids=$pids"; tail -5 pipe.tr; fi

# strace -c: fixed writes 5 times, opens 3 times (one fails), closes 4 times.
"$S" -c -o sum.txt "$F" > /dev/null
row() { awk -v n="$1" '$NF == n { print ($5 ~ /^[0-9]+$/ && NF == 6) ? $4 "/" $5 : $4 "/0" }' sum.txt; }
if grep -q '^% time' sum.txt && grep -q ' total$' sum.txt && [ "$(row write)" = 5/0 ] && [ "$(row open)" = 3/1 ] &&
  [ "$(row close)" = 4/0 ]; then ok summary
else bad summary "write=$(row write) open=$(row open) close=$(row close)"; cat sum.txt; fi

# strace -p: attach to a running program, see it sleep, detach on SIGINT
# (strace then exits 130, as from any SIGINT).
"$F" spin 100 > spin.out &
victim=$!
sleep 1
"$S" -p $victim -o attach.tr 2> attach.err &
tracer=$!
sleep 1
kill -INT $tracer
wait $tracer
st=$?
wait $victim
vst=$?
sleeps=$(grep -c 'nanosleep' attach.tr)
if [ $st = 130 ] && [ $vst = 0 ] && grep -q 'spin done' spin.out && [ "$sleeps" -ge 2 ] && grep -q 'detached' attach.err; then
  ok attach
else bad attach "strace=$st victim=$vst sleeps=$sleeps"; cat attach.err; tail -3 attach.tr; cat spin.out; fi

# -e trace=: a name, a class, a negation.
"$S" -e trace=pipe2 -o one.tr "$F" > /dev/null
"$S" -e trace=%desc -o desc.tr "$F" > /dev/null
"$S" -e 'trace=!write' -o nowrite.tr "$F" > /dev/null
n1=$(grep -c '^pipe2(' one.tr)
nother=$(grep -vc '^pipe2(\|^+++\|^---' one.tr)
ndesc=$(grep -c '^\(read\|write\|close\|fstat\|lseek\|fchmod\|pipe2\|open\)(' desc.tr)
nmk=$(grep -c '^mkdir(' desc.tr)
nw=$(grep -c '^write(' nowrite.tr)
nr=$(grep -c '^read(' nowrite.tr)
if [ "$n1" = 1 ] && [ "$nother" = 0 ] && [ "$ndesc" -ge 15 ] && [ "$nmk" = 0 ] && [ "$nw" = 0 ] && [ "$nr" = 3 ]; then ok filters
else bad filters "pipe2=$n1 other=$nother desc=$ndesc mkdir=$nmk write=$nw read=$nr"; fi

# --seccomp-bpf (W38-S02): strace's own filter stops only at the calls -e
# names (SECCOMP_RET_TRACE, PTRACE_O_TRACESECCOMP); the others run untraced.
"$S" -f --seccomp-bpf -e trace=pipe2,write -o bpf.tr "$F" > /dev/null 2> bpf.err
sed 's/^[0-9][0-9]* *//' bpf.tr > bpf.calls # -f puts the pid first
bp=$(grep -c '^pipe2(' bpf.calls)
bw=$(grep -c '^write(' bpf.calls)
bo=$(grep -vc '^pipe2(\|^write(\|^+++\|^---' bpf.calls)
if [ "$bp" = 1 ] && [ "$bw" = 5 ] && [ "$bo" = 0 ] && ! grep -qi 'seccomp' bpf.err; then ok seccomp-bpf
else bad seccomp-bpf "pipe2=$bp write=$bw other=$bo"; cat bpf.err; fi

# BUG-0255: busybox's su, set-uid root, traced by its user stays that user and
# says so, as on Linux; untraced it is root and only wants a password.
if su --help 2>&1 | grep -q BusyBox; then
  traced=$("$S" -o su.tr su -c true root < /dev/null 2>&1)
  plain=$(su -c true root < /dev/null 2>&1)
  if echo "$traced" | grep -q 'must be suid' && ! echo "$plain" | grep -q 'must be suid'; then ok set-uid
  else bad set-uid "traced: $traced; untraced: $plain"; fi
fi
echo "sx: checks done"
