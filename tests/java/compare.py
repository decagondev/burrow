#!/usr/bin/env python3
"""compare.py - W45-S03, S04: OpenJDK's own tests on Burrow against the host.

Reads the "<test> <Passed|Failed|Error>" lines tests/java/run-jtreg.sh wrote
on the host (make java-host-tests) and on Burrow (make java-tests, the
results read back from the root disk; several files may be given, comma
separated, and the first line for a test wins) and wants every test that
passed on the host to pass on Burrow, unless tests/java/skips.txt names it
with a reason. A test named there that passes on Burrow is reported, so the
list shrinks as Burrow grows. With -prefix, only tests whose names start
with it are compared (a part of the list, S03's or S04's). Never writes.
Usage: compare.py [-prefix p,...] <host-results> <burrow-results>[,...] [skips.txt]
"""
import re
import sys


def results(paths):
    out = {}
    for path in paths.split(','):
        try:
            f = open(path, errors='replace')
        except FileNotFoundError:
            continue
        with f:
            for line in f:
                parts = line.split()
                if len(parts) == 2 and parts[1] in ('Passed', 'Failed', 'Error'):
                    out.setdefault(parts[0], parts[1])
    return out


def skips(path):
    out = {}
    with open(path) as f:
        for line in f:
            if line.lstrip().startswith('#'):
                continue
            # the reason follows a blank and '#': names hold '#' ("T.java#id0")
            m = re.search(r'\s#', line)
            text, why = (line[:m.start()], line[m.end():]) if m else (line, '')
            name = text.strip()
            if name:
                out[name] = why.strip()
    return out


def main(argv):
    prefixes = []
    if len(argv) > 1 and argv[0] == '-prefix':
        prefixes = argv[1].split(',')
        argv = argv[2:]
    if len(argv) < 2:
        sys.exit(__doc__)
    wanted = lambda n: not prefixes or any(n.startswith(p) for p in prefixes)
    host = {n: r for n, r in results(argv[0]).items() if wanted(n)}
    burrow = {n: r for n, r in results(argv[1]).items() if wanted(n)}
    skip = skips(argv[2] if len(argv) > 2 else 'tests/java/skips.txt')
    if not burrow:
        sys.exit('JAVA TESTS FAIL: no results in %s' % argv[1])
    bad, fixed, missing = [], [], []
    for name, res in sorted(host.items()):
        if res != 'Passed':
            continue
        got = burrow.get(name)
        if got is None:
            if name not in skip:
                missing.append(name)
        elif got != 'Passed' and name not in skip:
            bad.append('%s %s' % (got, name))
        elif got == 'Passed' and name in skip:
            fixed.append(name)
    hpass = sum(1 for r in host.values() if r == 'Passed')
    bpass = sum(1 for n, r in burrow.items() if r == 'Passed' and host.get(n) == 'Passed')
    print('java tests: %d of the host\'s %d passes pass on Burrow; %d named in skips.txt'
          % (bpass, hpass, sum(1 for n in skip if wanted(n))))
    for n in fixed:
        print('  passes now, drop it from skips.txt: %s' % n)
    for n in missing:
        print('  MISSING %s' % n)
    for n in bad:
        print('  %s' % n)
    if bad or missing:
        print('JAVA TESTS FAIL (%d differ, %d missing)' % (len(bad), len(missing)))
        sys.exit(1)
    print('JAVA TESTS PASS')


main(sys.argv[1:])
