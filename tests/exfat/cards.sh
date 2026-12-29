#!/usr/bin/env bash
# cards.sh - the two exFAT cards of make exfat-smoke (W56-S03), made on the
# host with the kernel's own code: <prefix>1.img, 6 GiB and sparse, with a
# photo folder, a folder to remove and a film of 4.5 GiB and 8 bytes;
# <prefix>2.img, small, of the same label; <prefix>3.img, smaller still.
#
# Usage: tests/exfat/cards.sh <mkexfat> <prefix>
set -euo pipefail
mk="$1"
one="${2}1.img"
two="${2}2.img"
text="${2}.txt"
put() { printf '%s\n' "$3" > "$text"; "$mk" put "$1" "$2" "$text"; }
"$mk" -size 6144 -label CARD format "$one"
"$mk" mkdir "$one" DCIM
"$mk" mkdir "$one" "DCIM/Été 2026"
put "$one" "DCIM/Été 2026/notes, 日本 😀.txt" "in the summer"
"$mk" mkdir "$one" old
for i in 1 2 3; do put "$one" "old/$i" "$i"; done
"$mk" -size 4608 grow "$one" film.mov
printf 'the end\n' > "$text"
"$mk" append "$one" film.mov "$text"
"$mk" -size 64 -label CARD format "$two"
put "$two" hello.txt "hello from the second card"
"$mk" -size 32 -label CARD format "${2}3.img"
put "${2}3.img" hello.txt "hello from the third card"
rm -f "$text"
