#!/bin/sh
# pydyn.sh - the dynamic python3 and a C extension (W30-S05): a venv of
# <python3> (the PYDYN disk's), then pip, with no index, builds
# tests/gcc/pyext (burrowext.c through its own backend, burrow_build.py,
# and gcc) and check.py imports it beside python3's shared modules. The
# same POSIX shell script on the host and on Burrow; its
# "pydyn: " lines are compared (tests/gcc/compare.py), its "time: " lines
# are seconds. Never writes outside <work-dir>.
#
# Usage: tests/gcc/pydyn.sh <work-dir> <python3>
# Docs: docs/04-plan/waves/WAVE-30-gcc.md (S05).
set -e
EXT="$(cd "$(dirname "$0")/pyext" && pwd)"
W="${1:?usage: pydyn.sh <work-dir> <python3>}"
PY="${2:?usage: pydyn.sh <work-dir> <python3>}"
rm -rf "$W" && mkdir -p "$W" && cd "$W"

step() {
  name="$1"; log="$2"; shift 2
  t0=$(date +%s)
  "$@" > "$log" 2>&1 || { tail -30 "$log"; echo "pydyn: $name FAILED"; exit 1; }
  echo "time: $name $(( $(date +%s) - t0 )) s"
}

step venv venv.log "$PY" -m venv venv
cp -R "$EXT" pyext
step pip-build pip-build.log venv/bin/python -m pip install --no-index ./pyext
venv/bin/python -m pip list 2>/dev/null | grep -E '^burrowext ' | sed 's/  */ /g; s/^/pydyn: installed /'
venv/bin/python "$EXT/check.py"
