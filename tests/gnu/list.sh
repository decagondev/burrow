#!/bin/bash
# list.sh - W46-S03: GNU's tools as scripts use them, one "gx:" line each,
# for the census under strace on the host (tests/regression/census-gnu.sh)
# and for gnu-smoke as burrow on Burrow, where tests/gnu/compare.py wants the
# host's lines. Each tool's common options and the GNU-only ones scripts
# lean on: sort -V, find -printf, sed -z, grep -P, ls --color, tar -z,
# cp --reflink=auto, df and stat -f over statfs, date -d, timeout, nohup.
# Every tool is GNU's, first on PATH (/opt/dev/bin on Burrow, build/dev-root/
# bin on the host): "which" checks that before anything runs. Prints nothing
# that differs between runs or machines: no owners, pids, times of day,
# directory sizes, file system names or paths of the work directory.
# Docs: docs/04-plan/waves/WAVE-46-bash-gnu.md (S03).
#
# Usage: bash list.sh <work-dir>
set -u
# TERM: GNU ls colors only for a terminal type it knows, and a host's
# container may set none (ls --color=always printed no colors there)
export LC_ALL=C TZ=UTC TERM=linux
W="${1:?usage: list.sh <work-dir>}"
mkdir -p "$W" && cd "$W" || exit 1
rm -rf ./* 2>/dev/null
say() { echo "gx: $1: $2"; }
check() { # name, then a test command: ok or FAIL
  local name=$1
  shift
  if "$@"; then say "$name" ok; else say "$name" FAIL; fi
}
# out <name> <command...>: the command's output on one line
out() {
  local name=$1
  shift
  say "$name" "$("$@" 2>&1 | tr '\n' '|')"
}

# every tool is GNU's: each says so in --version
for t in ls cp sort date stat df find xargs grep sed gawk diff cmp tar gzip patch timeout nohup; do
  v=$("$t" --version 2>/dev/null | head -1)
  case "$v" in
    *GNU*|*coreutils*|*findutils*|*"GNU Awk"*|*diffutils*|*gzip*|*patch*) ;;
    *) say "gnu $t" "FAIL ($v)" ;;
  esac
done
say "gnu tools" checked

# files with fixed contents and times
printf 'b 10\na 2\nc 1\na 10\n' > nums
printf 'v1.10\nv1.2\nv1.9\nv2.0\nv1.2.3\n' > vers
printf 'alpha\nbeta\ngamma\ndelta\n' > words
mkdir -p tree/sub/deep tree/other
printf 'one\n' > tree/a.txt
printf 'two two\n' > tree/sub/b.txt
printf 'three three three\n' > tree/sub/deep/c.c
printf '' > tree/other/empty
touch -d '2026-01-02 03:04:05' tree/a.txt tree/sub/b.txt tree/sub/deep/c.c tree/other/empty
chmod 640 tree/sub/b.txt

# coreutils
out "sort -k2n" sort -k2,2n -k1,1 nums
out "sort -V" sort -V vers
out "sort -u -r" sort -u -r nums
out "uniq -c" bash -c 'cut -d" " -f1 nums | sort | uniq -c'
out "cut tr" bash -c 'cut -c1-3 words | tr a-z A-Z'
out "wc" wc -l -w -c words
out "head tail" bash -c 'head -n 2 words; tail -n 1 words; tail -c 4 words'
out "nl paste" bash -c 'nl -ba words | paste -sd, -'
out "seq printf" bash -c 'seq -s, 8 3 20; seq -w 8 10; seq -f %04g 2 3; printf "%05.1f\n" 3.14159'
out "tac rev" bash -c 'tac words | head -1'
out "md5sum sha256sum" bash -c 'md5sum words; sha256sum words'
out "base64" bash -c 'base64 words | base64 -d | wc -c'
out "date -d" date -d '2026-03-01 12:00 UTC +36 hours' '+%F %T %A %j %s'
out "date -d @" date -u -d @1700000000 '+%c'
out "date -r" date -r tree/a.txt '+%F %T'
out "stat -c" stat -c '%n %s %a %F' tree/a.txt tree/sub/b.txt tree/other/empty
check "stat -f" bash -c 'b=$(stat -f -c "%b %S" .); set -- $b; [ "$1" -gt 0 ] && [ "$2" -gt 0 ]'
check "df" bash -c 'df -P . | awk "NR == 2 && \$2 > 0 { ok = 1 } END { exit !ok }"'
check "df -h" bash -c 'df -h . | head -1 | grep -q "^Filesystem *Size *Used *Avail"'
out "ls" ls tree tree/sub
out "ls -R" ls -R tree
out "ls --color" bash -c 'ls --color=always tree | cat -v'
out "ls -l file" bash -c 'ls -l --time-style=+%F tree/a.txt | cut -d" " -f1,5-'
out "du" du -b tree/sub/deep/c.c
out "cp -a" bash -c 'cp -a tree copy && stat -c "%n %a %Y" copy/a.txt copy/sub/b.txt'
out "cp --reflink=auto" bash -c 'cp --reflink=auto tree/a.txt r.txt && cat r.txt'
out "cp -r -u" bash -c 'cp -r -u tree copy2 && find copy2 | sort'
out "mv ln -s" bash -c 'mv r.txt m.txt && ln -s m.txt link && readlink link && cat link'
out "realpath" bash -c 'cd tree/sub && realpath --relative-to=.. deep/c.c'
out "install -m" bash -c 'install -m 751 -D tree/a.txt inst/bin/a && stat -c "%a" inst/bin/a'
out "mktemp" bash -c 'f=$(mktemp -p . tmp.XXXXXX) && [ -f "$f" ] && echo made'
out "split" bash -c 'split -l 2 -d words part. && ls part.*'
out "dd" bash -c 'dd if=words of=dd.out bs=4 count=3 status=none && cat dd.out'
out "truncate" bash -c 'truncate -s 1M big && stat -c %s big'
out "env -i" bash -c 'env -i A=1 B=2 "$(type -P env)"'
check "timeout" bash -c 'timeout 1 sleep 10; [ $? = 124 ]'
check "timeout -s KILL" bash -c 'exec 2>/dev/null; timeout -s KILL 1 sleep 10; [ $? = 137 ]'
out "nohup" bash -c 'nohup bash -c "trap -p HUP; echo ran" > nh.out 2>/dev/null; cat nh.out'
out "id -u" bash -c '[ "$(id -u)" = "$(stat -c %u words)" ] && echo same'
out "test -nt" bash -c 'touch -d "2027-01-01" newer; [ newer -nt tree/a.txt ] && echo newer'
out "chmod chgrp" bash -c 'chmod u=rwx,g=rx,o= tree/a.txt && stat -c %A tree/a.txt'
out "basename dirname" bash -c 'basename -s .c tree/sub/deep/c.c; dirname tree/sub/deep/c.c'
out "expr factor" bash -c 'expr 6 \* 7; factor 360'
out "numfmt" numfmt --to=iec 1048576 1536
out "sha1sum -c" bash -c 'sha1sum words > s && sha1sum -c s'
out "od" od -An -c -N 6 words
out "comm join" bash -c 'printf "a\nb\nc\n" > x; printf "b\nc\nd\n" > y; comm -12 x y; join x y'

# findutils
out "find -printf" bash -c 'find tree -printf "%y %d %m %p\n" | sort; find tree -type f -printf "%s %TY %f\n" | sort'
out "find -newer -type" bash -c 'find tree -type f -newer tree/sub/b.txt | sort; find tree -name "*.c" -o -name "*.txt" | sort'
out "find -mtime -exec" bash -c 'find tree -type f -perm 640 -exec basename {} \;'
out "find -print0 xargs -0" bash -c 'find tree -type f -print0 | sort -z | xargs -0 wc -c'
out "xargs -n -I" bash -c 'printf "1 2 3 4\n" | xargs -n 2 echo; printf "x\ny\n" | xargs -I{} echo [{}]'
out "find -maxdepth -empty" find tree -maxdepth 2 -empty

# grep
out "grep -r -n" grep -rn three tree
out "grep -P" grep -oP '(?<=e)\w+?(?=a)' words
out "grep -E -c" grep -Ec '^(a|g)' words
out "grep -w -i -v" bash -c 'printf "Two\ntwofold\n" | grep -wi two; grep -v a words'
out "grep -l -L" bash -c 'grep -rl two tree; grep -rL two tree | sort'
out "grep --color" bash -c 'grep --color=always ph words | cat -v'
out "grep -z" bash -c 'printf "a1\0b2\0a3\0" | grep -z ^a | tr "\0" ,'

# sed
out "sed s///g" sed 's/e/E/g' words
out "sed -n p" sed -n '2,3p' words
out "sed -E" sed -E 's/(.)(.)/\2\1/' words
out "sed -z" bash -c 'sed -z "s/\n/,/g" words'
out "sed -i" bash -c 'cp words w2 && sed -i.bak "1d" w2 && cat w2 w2.bak | wc -l'
out "sed a i c" sed -e '1i\top' -e '$a\bottom' -e '/beta/c\BETA' words

# gawk
out "awk sum" awk '{ s += $2 } END { print s, NR }' nums
out "awk -F printf" awk -F, '{ printf "%-3s|%3d\n", $1, $2 }' <<< 'ab,5'
out "gawk asort" gawk '{ a[NR] = $0 } END { n = asort(a); for (i = 1; i <= n; i++) printf "%s ", a[i]; print "" }' words
out "gawk gensub" gawk '{ print gensub(/(a)/, "<\\1>", "g") }' words
out "gawk strftime" gawk 'BEGIN { print strftime("%F %T", 1700000000, 1) }'
out "gawk FPAT" gawk 'BEGIN { FPAT = "([^,]+)|(\"[^\"]+\")" } { print NF, $2 }' <<< 'a,"b,c",d'
out "gawk BEGINFILE" gawk 'BEGINFILE { printf "%s ", FILENAME } END { print "" }' words nums
out "awk -v ENVIRON" bash -c 'X=7 awk -v y=3 "BEGIN { print ENVIRON[\"X\"] * y }"'

# diffutils and patch
printf 'one\ntwo\nthree\nfour\n' > old
printf 'one\n2\nthree\nfour\nfive\n' > new
out "diff -u" bash -c 'diff -u old new | tail -n +3'
out "diff -q -r" bash -c 'diff -qr tree copy; echo exit $?'
out "cmp" bash -c 'cmp old new; echo exit $?'
out "diff3 sdiff" bash -c 'diff3 old new old | head -3; sdiff -s -w 30 old new'
out "patch" bash -c 'diff -u old new > p.diff; cp old target && patch -s target < p.diff && cmp target new && echo patched'
out "patch -R" bash -c 'patch -s -R target < p.diff && cmp target old && echo reversed'

# tar and gzip
out "gzip" bash -c 'cp words g && gzip -9 g && gzip -l g.gz | tail -1 | awk "{ print \$2 }"; gunzip -c g.gz | wc -l'
out "zcat zgrep" bash -c 'zcat g.gz | head -1; zgrep gam g.gz'
out "tar -czf -tzf" bash -c 'tar -czf t.tgz tree && tar -tzf t.tgz | sort'
out "tar -xzf" bash -c 'mkdir xt && tar -xzf t.tgz -C xt && diff -r tree xt/tree && stat -c "%a %Y" xt/tree/sub/b.txt'
out "tar --sort --mtime" bash -c 'tar --sort=name --mtime=@0 --owner=0 --group=0 --numeric-owner -cf r.tar tree && md5sum < r.tar'
out "tar -tvf" bash -c 'tar -tvf r.tar | awk "{ print \$1, \$3, \$6 }"'
out "tar --exclude -r" bash -c 'tar -cf e.tar --exclude="*.c" tree && tar -rf e.tar words && tar -tf e.tar | sort'
out "gzip -t" bash -c 'gzip -t g.gz && echo intact; printf junk > bad.gz; gzip -t bad.gz 2>/dev/null; echo exit $?'

say "list" done
