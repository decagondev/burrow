#!/usr/bin/env python3
"""compare.py - Go's list on Burrow against the host's (W43-S03).

Reads the "go: " result lines tests/go/list.sh printed on the host (its
output file) and on Burrow (the smoke's serial log, where the typed command
lines start with the shell's prompt and are not results), and fails (exit
1) unless Burrow printed the same lines in the same order, the host's last
ending with " done". The same release builds the same programs on both, so
any difference is the kernel under the toolchain. W43-S06: -prefix cgo
compares tests/go/cgo/cgo.sh's "cgo: " lines the same way. W46-S01:
-label names the result lines' owner (BASH for tests/bash/census.sh's
"bx: " lines); GO by default. W48-S07: control sequences at a line's start (a
terminal query such as ESC [ 6n another program wrote first) are dropped.

Usage: tests/go/compare.py [-prefix <word>] [-label <NAME>] <host-output> <burrow-serial-log>
Docs: docs/04-plan/waves/WAVE-43-go-toolchain.md.
"""
import re
import sys

RESULT = re.compile(r"^go: .*$")
LEADING_CSI = re.compile(r"^(?:\x1b\[[0-9;?]*[A-Za-z])+")


def results(path):
    out = []
    for raw in open(path, errors="replace"):
        line = LEADING_CSI.sub("", raw.replace("\r", "").rstrip("\n"))
        if RESULT.match(line):
            out.append(line)
    return out


def main():
    global RESULT
    args = sys.argv[1:]
    if args[:1] == ["-prefix"]:
        RESULT = re.compile(r"^%s: .*$" % re.escape(args[1]))
        args = args[2:]
    label = "GO"
    if args[:1] == ["-label"]:
        label, args = args[1], args[2:]
    host, burrow = results(args[0]), results(args[1])
    if not host or not host[-1].endswith(" done"):
        print("%s COMPARE FAIL: the host's run did not finish (%d lines)" % (label, len(host)))
        return 1
    if burrow != host:
        print("%s COMPARE FAIL: Burrow's lines differ from the host's" % label)
        for i in range(max(len(host), len(burrow))):
            h = host[i] if i < len(host) else "(none)"
            b = burrow[i] if i < len(burrow) else "(none)"
            print("  %s host %-45s burrow %s" % ("  " if h == b else "!=", h, b))
        return 1
    print("%s COMPARE PASS (%d lines, the same on Burrow as on the host)" % (label, len(host)))
    return 0


if __name__ == "__main__":
    sys.exit(main())
