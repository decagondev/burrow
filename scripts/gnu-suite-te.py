#!/usr/bin/env python3
"""gnu-suite-te.py - fixes a GNU package's TESTS_ENVIRONMENT for Burrow (W46-S05).

Usage: scripts/gnu-suite-te.py <te.sh> <build-test-dir>

scripts/gnu-suite-pkg.sh writes <te.sh> from the build's Makefile. Where it
works out built_programs by running make over the build's Makefiles at
check time (diffutils: built_programs="`... make -s ... spy ...`"), that
command is run here, in <build-test-dir> on the host, and its answer written
in its place: on Burrow there is no make for it and the Makefiles name the
host's paths. Never writes anything but <te.sh>.
Docs: docs/04-plan/waves/WAVE-46-bash-gnu.md (S05).
"""
import re
import subprocess
import sys

path, where = sys.argv[1], sys.argv[2]
with open(path) as f:
    text = f.read()
m = re.search(r'built_programs="`([^`]*)`"', text)
if m:
    value = subprocess.run(['sh', '-c', m.group(1)], cwd=where, capture_output=True,
                           text=True, check=True).stdout.strip()
    text = text[:m.start()] + "built_programs='" + value + "'" + text[m.end():]
    with open(path, 'w') as f:
        f.write(text)
