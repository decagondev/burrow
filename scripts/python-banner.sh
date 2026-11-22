#!/bin/sh
# python-banner.sh - CPython's source with Burrow's name in the REPL's
# start-up line (W30-S05): copies <src> to <dst> and changes Modules/main.c's
# banner from "Python <version> on <sys.platform>" to "... on burrow".
# Only that line: sys.platform stays "linux" (the standard library, pip
# and packages choose their Linux paths by it, and Burrow serves Linux's
# calls, ADR-0006); os.uname() and platform.system() already say Burrow.
# Used by scripts/python-cpython.sh and scripts/python-dyn.sh. Never writes
# outside <dst>; never touches <src>, the unpacked download.
# Docs: docs/04-plan/waves/WAVE-30-gcc.md (S05).
#
# Usage: scripts/python-banner.sh <src> <dst>
set -eu
SRC="${1:?usage: python-banner.sh <src> <dst>}"
DST="${2:?usage: python-banner.sh <src> <dst>}"
OLD='"Python %s on %s\n", Py_GetVersion(), Py_GetPlatform()'
NEW='"Python %s on burrow\n", Py_GetVersion()'
case "$DST" in /*/*) ;; *) echo "python-banner: <dst> must be an absolute path below /"; exit 1 ;; esac
rm -r -f -- "$DST"
cp -R "$SRC" "$DST"
grep -qF "$OLD" "$DST/Modules/main.c" || { echo "python-banner: the banner line is not in $SRC/Modules/main.c"; exit 1; }
sed -i 's/"Python %s on %s\\n", Py_GetVersion(), Py_GetPlatform()/"Python %s on burrow\\n", Py_GetVersion()/' "$DST/Modules/main.c"
grep -qF "$NEW" "$DST/Modules/main.c" || { echo "python-banner: patching $DST/Modules/main.c failed"; exit 1; }
