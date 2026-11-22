#!/usr/bin/env python3
"""compare.py - the toolchain's lists on Burrow against the host's (W30-S02).

Reads the result lines ("gcc: ", "g++: ", "port: " and "pydyn: ") that
tests/gcc's scripts (list.sh, ports.sh from S03, cxx.sh from S04, pydyn.sh
from S05) printed on the host (their output file) and on Burrow (the
smoke's serial log, where the typed command lines start with the shell's
prompt and are not results), and fails (exit 1) unless Burrow printed the
same lines in the same order, the host's last ending with " done". The programs the list builds
print the same thing wherever they run, so any difference is the toolchain
or the kernel under it.

Usage: tests/gcc/compare.py <host-output> <burrow-serial-log>
Docs: docs/04-plan/waves/WAVE-30-gcc.md.
"""
import re
import sys

RESULT = re.compile(r"^(gcc|g\+\+|port|pydyn): .*$")


def results(path):
    out = []
    for raw in open(path, errors="replace"):
        line = raw.replace("\r", "").rstrip("\n")
        if RESULT.match(line):
            out.append(line)
    return out


def main():
    host, burrow = results(sys.argv[1]), results(sys.argv[2])
    if not host or not host[-1].endswith(" done"):
        print("GCC COMPARE FAIL: the host's run did not finish (%d lines)" % len(host))
        return 1
    if burrow != host:
        print("GCC COMPARE FAIL: Burrow's lines differ from the host's")
        for i in range(max(len(host), len(burrow))):
            h = host[i] if i < len(host) else "(none)"
            b = burrow[i] if i < len(burrow) else "(none)"
            print("  %s host %-45s burrow %s" % ("  " if h == b else "!=", h, b))
        return 1
    print("GCC COMPARE PASS (%d lines, the same on Burrow as on the host)" % len(host))
    return 0


if __name__ == "__main__":
    sys.exit(main())
