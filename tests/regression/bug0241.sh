#!/bin/sh
# bug0241.sh - build and run BUG-0241's test (tests/regression/bug0241.c)
# against user/emu/rdp/rdptestd-say.c with the host's cc; in make keys-lint.
# Docs: docs/living/BUGS_AND_MITIGATIONS.md.
set -e
D=$(mktemp -d)
trap 'rm -rf "$D"' EXIT
${CC:-cc} -O2 -Wall -Werror -pthread -Iuser/emu/rdp -o "$D/t" tests/regression/bug0241.c user/emu/rdp/rdptestd-say.c
"$D/t" "$D/log"
