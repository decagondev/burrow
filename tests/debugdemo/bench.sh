# bench.sh - make debug-bench's runs of dbench (W35-S07), the same on the
# host and on Burrow: getppid plain and under strace -o /dev/null, under
# dbench's own PTRACE_SYSCALL loop, and single steps per second; "db:"
# lines, then "db: done". Never writes anything but /dev/null.
# Usage: sh bench.sh <strace> <dbench>
S=$1 D=$2
"$D" calls 20000 plain
"$S" -o /dev/null "$D" calls 2000 strace
"$D" traced 2000
"$D" steps 20000
echo "db: done"
