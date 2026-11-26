#!/bin/sh
# search.sh - W34-S06: ripgrep and fd on a small tree, for the census on
# the host and on Burrow (busybox sh): a tree of C files, notes and a
# .gitignore in <work>; rg searches it (a count, line numbers, a glob,
# --files, ignored files left out, four threads), fd finds by name, by
# extension and by type and runs a command on each match (-x). Prints "tx:"
# lines; a check that fails prints FAIL. Never writes outside <work>.
# Docs: docs/04-plan/waves/WAVE-34-dev-tools.md (S06).
#
# Usage: search.sh <bin-dir with rg and fd> <work-dir>
B=$1
W=$2
mkdir -p "$W/tree/src/sub" "$W/tree/docs" "$W/tree/build"
cd "$W/tree" || exit 1
printf 'build/\n' > .gitignore
printf 'int main(void) { return burrow(); }\n' > src/main.c
printf 'int burrow(void) { return 42; }\n' > src/sub/burrow.c
printf 'static int helper;\n' > src/sub/helper.c
printf 'burrow notes\nmore notes\n' > docs/notes.txt
printf 'int burrow_copy;\n' > build/out.c
check() { if [ "$2" = "$3" ]; then echo "tx: $1 ok"; else echo "tx: $1 FAIL (got '$2', want '$3')"; fi; }
check "rg count" "$("$B/rg" --no-require-git -c burrow src | sort | tr '\n' ' ')" "src/main.c:1 src/sub/burrow.c:1 "
check "rg line" "$("$B/rg" --no-require-git -n 'return 42' .)" "./src/sub/burrow.c:1:int burrow(void) { return 42; }"
check "rg glob" "$("$B/rg" --no-require-git -l -g '*.txt' burrow .)" "./docs/notes.txt"
check "rg files" "$("$B/rg" --no-require-git --files | sort | tr '\n' ' ')" "docs/notes.txt src/main.c src/sub/burrow.c src/sub/helper.c "
check "rg ignored" "$("$B/rg" --no-require-git -l burrow_copy .; echo $?)" "1"
check "rg threads" "$("$B/rg" --no-require-git -j4 -c int . | wc -l | tr -d ' ')" "3"
check "fd name" "$("$B/fd" --no-require-git burrow)" "src/sub/burrow.c"
check "fd ext" "$("$B/fd" --no-require-git -e c | sort | tr '\n' ' ')" "src/main.c src/sub/burrow.c src/sub/helper.c "
check "fd dirs" "$("$B/fd" --no-require-git -t d | sort | tr '\n' ' ')" "docs/ src/ src/sub/ "
check "fd exec" "$("$B/fd" --no-require-git -e c -j1 -x wc -l | awk '{s+=$1} END {print s}')" "3"
echo "tx: search done"
