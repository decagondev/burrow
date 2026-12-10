# tests/gnu/smoke-suite.sh - a few of each GNU package's own tests on Burrow
# for make gnu-smoke's second boot (W46-S05), run from the GNUSUITE disk as
# burrow: sh /mnt/smoke-suite.sh. Reads /mnt/smoke-list.txt ("<package>
# <entry>"), runs each package's entries through /mnt/run-gnu.sh four at a
# time in ~/cs, prints "gnu-suite-smoke: <pkg> N of M" and ends with
# "gnu-suite-smoke: PASS" only if every one passed (else FAIL and the failing
# names). Never writes outside ~/cs. Docs: WAVE-46-bash-gnu.md (S05).
export PATH=/opt/dev/bin:/opt/gcc/bin:/bin:/sbin:/usr/bin:/usr/sbin
W=~/cs; rm -rf $W; mkdir -p $W
bad=
for p in $(grep -v '^#' /mnt/smoke-list.txt | cut -d' ' -f1 | uniq); do
  grep "^$p " /mnt/smoke-list.txt | cut -d' ' -f2- > $W/list-$p.txt
  bash /mnt/run-gnu.sh /mnt $p $W/list-$p.txt $W/$p 4 600 > $W/$p.log 2>&1
  n=$(grep -c '^ct: .* exit' $W/$p.log); ok=$(grep -c ' exit 0$' $W/$p.log)
  echo "gnu-suite-smoke: $p $ok of $n"
  [ "$ok" = "$(wc -l < $W/list-$p.txt)" ] || bad="$bad $(grep '^ct: .* exit' $W/$p.log | grep -v ' exit 0$' | cut -d' ' -f2 | tr '\n' ' ')"
  chmod -R u+w $W/$p/tree 2>/dev/null; rm -rf $W/$p/tree
done
if [ -z "$bad" ]; then echo "gnu-suite-smoke: PASS"; else echo "gnu-suite-smoke: FAIL$bad"; fi
