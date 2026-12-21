#!/usr/bin/env bash
# census-alpine.sh - W52-S01: which system calls do Alpine 3.25's programs
# make? On the host, in the image pinned as alpine325 (scripts/pod-images.py)
# with the host's podman or docker (APK_ENGINE), no network, and the package
# cache (scripts/apk-mirror.py, ~/.cache/burrow-apk) as the only repository:
# apk adds user/apk/packages.txt, then mc, htop, ncdu, mousepad, galculator,
# ristretto, qterminal, qalculate-qt, xdpyinfo, mpg123, aplay, sox's play,
# amixer and Firefox ESR (headless and in a window) run under strace
# (tests/regression/census-alpine-run.sh); since W53-S01 also each W53
# group's programs doing their test's work on the files
# tests/regression/census-alpine-work.py writes. Compares the calls' names with
# tests/regression/census-alpine.txt and the /proc and /sys paths and
# ioctl requests (tests/regression/census-files.py) with
# census-alpine-files.txt:
#
#   new name   -> FAIL: add it to census-alpine.txt with its Linux number,
#                 and implement it in kernel/proc or name the slice that will
#                 (kernel/proc's TestCensusAlpine checks the file); a new
#                 path or ioctl goes into census-alpine-files.txt
#   name gone  -> fine (reported, not a failure)
#
# Never writes outside build/ and a temporary directory it removes.
# Usage: tests/regression/census-alpine.sh [build-dir]
set -euo pipefail
export LC_ALL=C   # comm and sort agree on the order
B="$(cd "${1:-build}" && pwd)"
CACHE="${APK_CACHE:-$HOME/.cache/burrow-apk}"
EXPECT=tests/regression/census-alpine.txt
FILES=tests/regression/census-alpine-files.txt
ENGINE="${APK_ENGINE:-$(command -v podman || command -v docker || true)}"
[ -n "$ENGINE" ] || { echo "ALPINE CENSUS SKIP (needs podman or docker on the host: TOOLCHAIN_SETUP.md)"; exit 0; }
python3 scripts/apk-mirror.py --cache "$CACHE" --offline > /dev/null 2>&1 \
  || { echo "ALPINE CENSUS SKIP (make apk-mirror fills $CACHE)"; exit 0; }
IMAGE="$(python3 scripts/apk-mirror.py --print-image)"
"$ENGINE" image inspect "$IMAGE" > /dev/null 2>&1 || "$ENGINE" pull -q "$IMAGE" > /dev/null

WORK="$(mktemp -d /tmp/burrow-alpine-census.XXXXXX)"
trap 'rm -rf "$WORK"' EXIT
mkdir -p "$WORK/out"
cp tests/regression/census-alpine-run.sh user/apk/packages.txt "$WORK/"
python3 tests/regression/census-alpine-work.py "$WORK"
printf '<html><body style="background:#2040c0"><h1>burrow census</h1></body></html>\n' > "$WORK/page.html"
python3 - "$WORK/red.png" <<'EOF'
import struct, sys, zlib
w = h = 64
def chunk(t, d): return struct.pack('>I', len(d)) + t + d + struct.pack('>I', zlib.crc32(t + d))
raw = b''.join(b'\0' + b'\xd0\x20\x20' * w for _ in range(h))
open(sys.argv[1], 'wb').write(b'\x89PNG\r\n\x1a\n' + chunk(b'IHDR', struct.pack('>IIBBBBB', w, h, 8, 2, 0, 0, 0))
                              + chunk(b'IDAT', zlib.compress(raw)) + chunk(b'IEND', b''))
EOF

OUT="$B/census-alpine.out"
"$ENGINE" run --rm --network none --security-opt seccomp=unconfined --security-opt label=disable --cap-add SYS_PTRACE --shm-size 1g \
  -v "$CACHE:/mirror:ro" -v "$WORK:/work:ro" -v "$WORK/out:/out" "$IMAGE" sh /work/census-alpine-run.sh > "$OUT" 2>&1 \
  || { echo "ALPINE CENSUS FAIL: the container failed:"; tail -20 "$OUT"; exit 1; }
grep -a '^ac: ' "$OUT"
grep -q '^ac: apk exit 0$' "$OUT" || { echo "ALPINE CENSUS FAIL: apk did not install the list from the mirror:"; tail -20 "$WORK/out/apk.stdout"; exit 1; }
grep -q '^ac: done$' "$OUT" || { echo "ALPINE CENSUS FAIL: the steps did not finish"; exit 1; }
[ -s "$WORK/out/ff.png" ] || { echo "ALPINE CENSUS FAIL: Firefox wrote no screenshot:"; tail "$WORK/out/ffheadless.stdout"; exit 1; }
for n in mc htop ncdu mousepad galculator ristretto qterminal qalculate xdpyinfo mpg123 aplay play amixer ffwindow \
         zathura mutool nsxiv feh thunar sodocx soxlsx sopdf writer calc ssconvert gnumeric gpggen gpgsign pass kpcli \
         keepassxc rsync resticinit resticbackup resticrestore rclone mpv inkscape inkscapewin gimp neomutt msmtp \
         thunderbird newsboat calimport calquery; do
  [ -s "$WORK/out/$n.strace" ] || { echo "ALPINE CENSUS FAIL: no trace of $n"; exit 1; }
done
rm -f "$B"/census-alpine-*.strace "$B"/census-alpine-*.stdout   # kept in build/ to read after a failure
for f in "$WORK"/out/*.strace "$WORK"/out/*.stdout; do cp "$f" "$B/census-alpine-$(basename "$f")"; done

for f in "$WORK"/out/*.strace; do python3 tests/regression/census-own.py "$f" /; done | sort -u > "$B/census-alpine.seen"
{ grep -v '^#' "$EXPECT" || true; } | awk 'NF {print $1}' | sort -u > "$B/census-alpine.expected"
python3 tests/regression/census-files.py "$WORK"/out/*.strace > "$B/census-alpine-files.seen"
{ grep -v '^#' "$FILES" || true; } | sed 's/ *#.*//; /^$/d' | sort -u > "$B/census-alpine-files.expected"
status=0
gone=$(comm -13 "$B/census-alpine.seen" "$B/census-alpine.expected")
[ -z "$gone" ] || echo "alpine census: no longer used: $(echo $gone)"
new=$(comm -23 "$B/census-alpine.seen" "$B/census-alpine.expected")
if [ -n "$new" ]; then
  echo "ALPINE CENSUS FAIL: new syscalls: $(echo $new)"
  echo "  add them to $EXPECT with their numbers (and implement them or name the slice)"
  status=1
fi
newf=$(comm -23 "$B/census-alpine-files.seen" "$B/census-alpine-files.expected")
if [ -n "$newf" ]; then
  echo "ALPINE CENSUS FAIL: new paths or ioctls (add them to $FILES):"
  echo "$newf" | sed 's/^/  /'
  status=1
fi
[ $status = 0 ] || exit 1
echo "ALPINE CENSUS PASS ($(wc -l < "$B/census-alpine.seen") syscalls, $(wc -l < "$B/census-alpine-files.seen") paths and ioctls; kernel/proc's TestCensusAlpine checks each call is served)"
