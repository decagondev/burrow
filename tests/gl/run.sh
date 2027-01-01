#!/bin/sh
# run.sh - part of Khronos' OpenGL ES conformance tests (scripts/glcts.sh),
# the same on Linux and on Burrow (busybox's sh will do): each case's name
# and how it ended, a line each, into OUT. Run from the tree's top.
# Docs: docs/05-testing/REAL_HARDWARE_BENCH.md (make gl-tests).
#
# Usage: run.sh gles2|gles3 'CASES' OUT
set -eu
m=$1 cases=$2 out=$3
export EGL_PLATFORM=surfaceless MESA_SHADER_CACHE_DISABLE=true
cd "$m"
./deqp-"$m" --deqp-case="$cases" --deqp-surface-type=pbuffer --deqp-gl-config-name=rgba8888d24s8ms0 \
  --deqp-surface-width=256 --deqp-surface-height=256 --deqp-visibility=hidden --deqp-watchdog=enable \
  --deqp-log-images=disable --deqp-log-shader-sources=disable --deqp-log-flush=disable --deqp-log-filename=/dev/null |
  awk -v q="'" '/^Test case / { split($0, a, q); name = a[2]; next }
    name != "" && /^  [A-Z]/ { print name, $1; n[$1]++; name = "" }
    /FATAL|^DONE/ { print > "/dev/stderr" }
    END { if (name != "") { print name, "Died"; n["Died"]++ } t = 0
      for (k in n) t += n[k]
      printf "gl-tests: %d cases, %d pass, %d not supported, %d neither\n", t, n["Pass"], n["NotSupported"], t - n["Pass"] - n["NotSupported"] > "/dev/stderr" }' > "$out"
