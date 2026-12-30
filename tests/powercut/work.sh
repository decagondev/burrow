# work.sh - what Burrow does when the power goes (W57-S06): sourced from
# the test volume at /mnt by powercut.py, "check" first, then "work" until
# the cut. Each step unpacks a tree, builds from it, renames it into place and
# syncs, then writes one file with fsync, removes an old tree, and leaves a
# file removed while it is open. The host is told what is safe; the next
# boot must find it. The marks are split so that no echo of a line is one.
for a in awk cat cp dd find grep gzip head ls mkdir mv rm seq sha256sum sort sync tar tail uniq xargs zcat; do alias $a="busybox $a"; done
cd /mnt

# check <last step synced> <last file fsynced>
check() {
  bad=0
  for n in $(seq $(($1 > 2 ? $1 - 2 : 1)) $1); do # older ones may be half removed
    (cd s$n && sha256sum -c sums >/tmp/sums 2>&1) || { echo "step $n is not whole"; grep -v ': OK$' /tmp/sums | head -n 5; bad=1; }
  done
  # a step that was on the disk before it could be said is done, and logged, again (BUG-0294)
  [ $1 = 0 ] || [ "$(uniq log | head -n $1)" = "$(seq $1)" ] || { echo "the log lacks lines"; bad=1; }
  if [ $2 != 0 ]; then
    [ "$(cat keep$2)" = "$(seq $2 $(($2 + 5000)))" ] || { echo "keep$2 is not whole"; bad=1; }
  fi
  echo check''ed $1 $2: $bad
}

# sync(2) tells nobody that it failed, on Linux either; a volume whose commit
# failed takes no change after it, so alive is made only if it did not.
step() {
  rm -rf new
  mkdir new && tar -xf src.tar -C new &&
    (cd new && find . -name '*.txt' | sort | xargs cat | awk '{ s += length($0); print s, $0 }' > built && gzip -k built &&
      find . -type f ! -name sums | sort | xargs sha256sum > sums) || return 1
  rm -rf s$1 && mv new s$1 && echo $1 >> log && sync && : > alive && echo syn''ced $1
  seq $1 $(($1 + 5000)) > /tmp/keep
  dd if=/tmp/keep of=keep$1 conv=fsync 2>/dev/null && echo fsyn''ced $1
  [ $1 -lt 4 ] || rm -rf s$(($1 - 3)) keep$(($1 - 3))
  exec 5>open && cat s$1/built >&5 && rm open
}

# work <first step>: until the power goes
work() {
  n=$1
  while step $n; do n=$((n + 1)); done
  echo step $n fai''led
}
