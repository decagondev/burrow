#!/usr/bin/env python3
"""compare.py - git's lists on Burrow against the host's (W34-S02).

The host runs tests/git/list.sh and remote.sh with their output in files;
Burrow runs them with every line of output prefixed ("gl: " for list.sh,
"gr: " for remote.sh) into the smoke's serial log, where typed command lines
start with the shell's prompt and are not results. Fails (exit 1) unless
Burrow printed each file's lines in the same order, each host file ending
with its " done" line. Authors and dates are fixed in both lists, so any
difference (an object's name, a count, a diff) is git or the kernel under it.

Usage: tests/git/compare.py <burrow-serial-log> <prefix>=<host-output> ...
Docs: docs/04-plan/waves/WAVE-34-dev-tools.md.
"""
import sys


def lines(path):
    return [raw.replace("\r", "").rstrip("\n") for raw in open(path, errors="replace")]


def main():
    log = lines(sys.argv[1])
    bad = 0
    for arg in sys.argv[2:]:
        prefix, path = arg.split("=", 1)
        host = [l for l in lines(path) if l.strip()]
        tag = prefix + ": "
        burrow = [l[len(tag):] for l in log if l.startswith(tag) and l[len(tag):].strip()]
        if not host or not host[-1].endswith(" done"):
            print("GIT COMPARE FAIL: the host's %s did not finish (%d lines)" % (path, len(host)))
            bad += 1
            continue
        if burrow != host:
            print("GIT COMPARE FAIL: Burrow's %s lines differ from the host's %s" % (tag.strip(), path))
            for i in range(max(len(host), len(burrow))):
                h = host[i] if i < len(host) else "(none)"
                b = burrow[i] if i < len(burrow) else "(none)"
                if h != b:
                    print("  line %d: host %r, burrow %r" % (i + 1, h, b))
            bad += 1
            continue
        print("git compare: %s %d lines the same as the host's" % (tag.strip(), len(host)))
    if bad:
        return 1
    print("GIT COMPARE PASS")
    return 0


if __name__ == "__main__":
    sys.exit(main())
