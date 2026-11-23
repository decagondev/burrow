#!/usr/bin/env python3
"""parcompare.py - does the parallel suite pass what the serial one does?
(E32.F01)

Usage: tests/parcompare.py <serial-log> <cpus> [<par-run-log>]

Collects every PASS line's name ("SMOKE PASS [disk]", "EXT2 HOME PASS",
"checkwav: PASS") from a serial `make test` log and from
build/par/<cpus>/*/make.log, plus the quick serial steps in <par-run-log>
(make test-par's own output) when it is given. Each name is counted, and a
name that passes fewer times in the parallel run than in the serial one is
printed. Targets run once (parallel.py's ONCE) count for every CPU
count. Exit status 1 if there is one.

What it must never do: treat the bracketed counts in a line (log lines,
checks) as part of its name, since those vary from run to run; or ignore a
name the parallel run is missing because it passed somewhere else.
Design: docs/05-testing/PARALLEL_SUITE.md.
"""
import collections
import glob
import os
import re
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
# The name is the text before PASS plus a [bracketed] smoke name after it.
PASS_RE = re.compile(r'^(?P<head>[A-Za-z0-9 :_-]*?)\s*PASS(?P<name> \[[^]]*\])?')


def names(path):
    counts = collections.Counter()
    with open(path, errors='replace') as f:
        for line in f:
            m = PASS_RE.match(line.rstrip('\n'))
            if m and m.group('head').strip():
                counts[f"{m.group('head').strip()} PASS{m.group('name') or ''}"] += 1
    return counts


def main():
    if len(sys.argv) not in (3, 4):
        raise SystemExit(__doc__.split('\n\n')[1])
    serial = names(sys.argv[1])
    par = collections.Counter()
    sys.path.insert(0, os.path.join(ROOT, 'tests'))
    from parallel import ONCE   # run once, in the first count's folder
    logs = glob.glob(os.path.join(ROOT, 'build', 'par', sys.argv[2], '*', 'make.log'))
    for t in ONCE:
        once = glob.glob(os.path.join(ROOT, 'build', 'par', '*', t, 'make.log'))
        if once and not any(os.path.basename(os.path.dirname(l)) == t for l in logs):
            logs.append(once[0])
    for log in sorted(logs):
        par.update(names(log))
    if len(sys.argv) == 4:
        par.update(names(sys.argv[3]))
    missing = {n: c - par[n] for n, c in serial.items() if par[n] < c}
    extra = {n: c - serial[n] for n, c in par.items() if serial[n] < c}
    for n, c in sorted(missing.items()):
        print(f'missing {c}x: {n}')
    for n, c in sorted(extra.items()):
        print(f'extra {c}x: {n}')
    total = sum(serial.values())
    print(f'parcompare: {total} serial PASS lines, {sum(missing.values())} missing, '
          f'{sum(extra.values())} extra on {sys.argv[2]} CPUs')
    sys.exit(1 if missing else 0)


if __name__ == '__main__':
    main()
