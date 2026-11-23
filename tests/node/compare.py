#!/usr/bin/env python3
"""compare.py - W31-S03: Node's own test files on Burrow against the host.

Reads the "node-test: RESULT file ms" lines tests/node/run.js printed on the
host (make node-host-tests) and on Burrow (make node-tests: the results file
read back from the root disk, and the "nt: n/total result file ms" progress
lines of the serial log, which hold what a run that never ended finished)
and wants every file that passed on the host to pass on Burrow, unless
tests/node/skips.txt names it with a reason. A file named there that passes
on Burrow is reported, so the list shrinks as Burrow grows. Never writes.
Usage: compare.py <host-out> <burrow-out>[,<burrow-log>...] [skips.txt]
"""
import re
import sys

LINE = re.compile(r'(?:node-test:|nt: \d+/\d+) (PASS|FAIL|SKIP|TIMEOUT|pass|fail|skip|timeout) (\S+) (\d+)')


def results(paths):
    out = {}
    for path in paths.split(','):
        try:
            f = open(path, errors='replace')
        except FileNotFoundError:
            continue
        with f:
            for line in f:
                m = LINE.search(line)
                if m:
                    out.setdefault(m.group(2), (m.group(1).upper(), int(m.group(3))))
    return out


def skips(path):
    out = {}
    with open(path) as f:
        for line in f:
            text, _, why = line.partition('#')
            name = text.strip()
            if name:
                out[name] = why.strip()
    return out


def main():
    if len(sys.argv) < 3:
        sys.exit(__doc__)
    host, burrow = results(sys.argv[1]), results(sys.argv[2])
    skip = skips(sys.argv[3] if len(sys.argv) > 3 else 'tests/node/skips.txt')
    if not burrow:
        sys.exit('NODE TESTS FAIL: no results in %s' % sys.argv[2])
    bad, fixed, missing = [], [], []
    for name, (res, _) in sorted(host.items()):
        if res != 'PASS':
            continue
        got = burrow.get(name)
        if got is None:
            missing.append(name)
        elif got[0] != 'PASS' and name not in skip:
            bad.append('%s %s' % (got[0], name))
        elif got[0] == 'PASS' and name in skip:
            fixed.append(name)
    passed = sum(1 for r, _ in burrow.values() if r == 'PASS')
    hms = sum(ms for r, ms in host.values() if r == 'PASS')
    bms = sum(ms for n, (r, ms) in burrow.items() if r == 'PASS' and host.get(n, ('',))[0] == 'PASS')
    print('node tests: %d of %d passed on Burrow; %d named in skips.txt; time per file %.1fx the host\'s'
          % (passed, len(burrow), len(skip), bms / hms if hms else 0))
    for n in fixed:
        print('  passes now, drop it from skips.txt: %s' % n)
    for n in missing:
        print('  MISSING %s' % n)
    for n in bad:
        print('  %s' % n)
    if bad or missing:
        print('NODE TESTS FAIL (%d differ, %d missing)' % (len(bad), len(missing)))
        sys.exit(1)
    print('NODE TESTS PASS')


main()
