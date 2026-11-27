# trace-fixed.sh - trace tests/strace/fixed three ways and print each trace
# with a prefix (W35-S04): "sf:plain: " for strace of fixed, "sf:filter: "
# for -e trace=%file,close, "sf:fork: " for strace -f of fixed fork. Run on
# the host (make strace-smoke's expected lines) and on Burrow (the serial
# log); tests/strace/compare.py wants the two the same but for addresses,
# ids and times. It runs fixed in <work>, which it makes and empties (on a
# file system that keeps modes: not /mnt/c on WSL), and
# must never write anywhere else.
# Usage: sh trace-fixed.sh <strace> <fixed> <work>
S=$1 F=$2 W=$3
rm -rf "$W" && mkdir -p "$W" && cd "$W" || exit 1
"$S" -o plain.tr "$F" > /dev/null
"$S" -e trace=%file,close -o filter.tr "$F" > /dev/null
"$S" -f -o fork.tr "$F" fork > /dev/null
for c in plain filter fork; do
  sed "s/^/sf:$c: /" $c.tr
done
echo "sf: traced"
