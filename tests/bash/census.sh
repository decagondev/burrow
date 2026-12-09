#!/bin/bash
# census.sh - W46-S01: bash's own features as a script uses them, one "bx:"
# line each, for the census under strace on the host
# (tests/regression/census-bash.sh) and for bash-smoke on Burrow, where
# tests/bash/compare.py wants the host's lines. Arrays, [[ ]], process
# substitution both ways, here-documents, coproc, wait -n, traps and
# signals to itself, ulimit, read -t, mapfile, descriptors above 9 and
# {fd} names, /dev/fd, BASHPID, pipefail, extglob and globstar, 5.3's
# ${ cmd; } substitution, printf's %(..)T, symlinked directories. Only
# builtins and commands busybox and the host's coreutils print alike
# (sleep, cat, mkfifo, ln, mkdir, rm, ls -1). Prints nothing that differs
# between runs (no pids, times or paths of the work directory).
# Docs: docs/04-plan/waves/WAVE-46-bash-gnu.md (S01).
#
# Usage: bash census.sh <work-dir>
set -u
W="${1:?usage: census.sh <work-dir>}"
mkdir -p "$W" && cd "$W" || exit 1
ok() { echo "bx: $1 ${2:-ok}"; }
check() { # name, then a test command: ok or FAIL
  local name=$1
  shift
  if "$@"; then ok "$name"; else ok "$name" FAIL; fi
}

a=(one two three)
a+=(four)
check arrays [ "${#a[@]} ${a[2]} ${a[*]:1:2}" = "4 three two three" ]
declare -A m=([x]=1 [y]=2)
m[z]=3
check assoc [ "${#m[@]} ${m[y]}" = "3 2" ]
check regex eval '[[ "burrow-46" =~ ^([a-z]+)-([0-9]+)$ && ${BASH_REMATCH[2]} == 46 ]]'

read -r got < <(echo psub-in)
check psub-in [ "$got" = psub-in ]
echo psub-out > >(cat > psub.txt)
wait $!
read -r got < psub.txt
check psub-out [ "$got" = psub-out ]
n=0
while read -r line; do n=$((n + ${#line})); done < <(printf '%s\n' ab cde)
check psub-while [ "$n" = 5 ]

cat > here.txt <<EOF
a ${a[0]}
$((6 * 7))
EOF
check heredoc [ "$(cat here.txt)" = "a one
42" ]
read -r got <<< "here string"
check herestring [ "$got" = "here string" ]

coproc UP { while read -r l; do echo "co:$l"; done; }
echo ping >&"${UP[1]}"
read -r got <&"${UP[0]}"
exec {UP[1]}>&-
wait "$UP_PID" 2>/dev/null
check coproc [ "$got" = co:ping ]

sleep 2 & slow=$!
sleep 0.1 & fast=$!
wait -n -p first "$slow" "$fast"
check wait-n [ "$first" = "$fast" ]
kill "$slow" 2>/dev/null
wait "$slow" 2>/dev/null
check wait-status [ $? = 143 ]

hits=0
trap 'hits=$((hits + 1))' USR1
kill -USR1 $$
kill -USR1 $BASHPID
trap - USR1
check trap-usr1 [ "$hits" = 2 ]
got=$(trap 'echo exit-trap' EXIT; exit 3)
check trap-exit [ "$got" = exit-trap ]
{ (kill -TERM $BASHPID; echo not-reached); } 2>/dev/null
check self-term [ $? = 143 ]

check ulimit-n [ "$(ulimit -n)" -ge 64 ]
check ulimit-set [ "$(ulimit -n 40; ulimit -n)" = 40 ]
check ulimit-core [ "$( (ulimit -c 0; ulimit -c) )" = 0 ]

read -r -t 0.2 got < <(sleep 1; echo late)
check read-t [ $? -gt 128 ]
mkfifo fifo
(sleep 0.2; echo late > fifo) &
read -r got < fifo
check fifo [ "$got" = late ]
wait

mapfile -t lines < <(printf '%s\n' l1 l2 l3)
check mapfile [ "${#lines[@]} ${lines[2]}" = "3 l3" ]

exec 12> fd12.txt
echo twelve >&12
exec 12>&-
exec {named}> named.txt
echo named >&"$named"
exec {named}>&-
check fd-high [ "$(cat fd12.txt) $(cat named.txt)" = "twelve named" ]
exec 3< here.txt
read -r got < /dev/fd/3
exec 3<&-
check dev-fd [ "$got" = "a one" ]
check dev-stdin [ "$(echo via-stdin | cat /dev/stdin)" = via-stdin ]

check bashpid [ "$(echo $BASHPID)" != $$ ]
set -o pipefail
false | true
check pipefail [ $? = 1 ]
true | false | true
check pipestatus [ "${PIPESTATUS[*]}" = "0 1 0" ]
set +o pipefail

mkdir -p g/a/b g/c
: > g/a/b/x.txt
: > g/c/y.txt
: > g/c/z.log
shopt -s globstar extglob nullglob
f=(g/**/*.txt)
check globstar [ "${f[*]}" = "g/a/b/x.txt g/c/y.txt" ]
f=(g/c/!(*.txt))
check extglob [ "${f[*]}" = g/c/z.log ]
shopt -u globstar extglob nullglob

got=${ echo funsub; }
check funsub [ "$got" = funsub ]
x=1
: ${ x=2; }
check funsub-scope [ "$x" = 2 ]
printf -v got '%(%Y)T' 0
check printf-time [ "$got" = 1970 ]
printf -v got '%05.1f|%-3s|%x' 3.14159 ab 255
check printf-v [ "$got" = "003.1|ab |ff" ]

ln -s g/a link
cd -P link && p=$(pwd -P) && cd "$W"
check cd-p [ "${p##*/}" = a ]
check symlink-l [ -L link ]

check umask [ "$( (umask 027; umask) )" = 0027 ]
check type-builtin [ "$(type -t cd)" = builtin ]
check command-v [ -n "$(command -v cat)" ]
echo 'sourced=yes' > s.sh
. ./s.sh
check source [ "$sourced" = yes ]
check arith [ $(( (1 << 40) % 1000 )) = 776 ]
check seconds [ "$SECONDS" -ge 0 ]
check epochrealtime eval '[[ $EPOCHREALTIME =~ ^[0-9]+\.[0-9]{6}$ ]]'
got=$( { echo out; echo err >&2; } 2>&1 >/dev/null )
check redirect-order [ "$got" = err ]
check noclobber eval '! (set -C; echo x > here.txt) 2>/dev/null'
check subshell-exit [ "$( (exit 7); echo $? )" = 7 ]
check ls-sorted [ "$(cd g/c && ls -1 | tr '\n' ' ')" = "y.txt z.log " ]
rm -rf g link fifo ./*.txt s.sh
echo "bx: census done"
