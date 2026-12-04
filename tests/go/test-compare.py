#!/usr/bin/env python3
"""test-compare.py - W43-S05: the kernel's Go tests on Burrow against the host.

Reads the `go test -json` events tests/go/run-kernel-tests.sh wrote on the
host (make go-kernel-host-tests) and on Burrow (read back from the root disk
with debugfs) and wants every test that passed on the host to pass on Burrow,
unless tests/go/skips.txt names it (`package Test` or a whole `package`, a
reason after '#'). A test named there that passes on Burrow is reported, so
the list shrinks as Burrow grows. With -only, only the host's packages that
Burrow ran are compared (a short list). Never writes.
Usage: test-compare.py [-only] <host.json> <burrow.json> [skips.txt]
"""
import json
import sys


def results(path):
    tests, pkgs = {}, {}
    with open(path, errors='replace') as f:
        for line in f:
            line = line.strip()
            if not line.startswith('{'):
                continue
            try:
                ev = json.loads(line)
            except ValueError:
                continue
            act, pkg = ev.get('Action'), ev.get('Package')
            if act not in ('pass', 'fail', 'skip') or not pkg:
                continue
            if ev.get('Test'):
                tests[(pkg, ev['Test'])] = act
            else:
                pkgs[pkg] = act
    return tests, pkgs


def skips(path):
    out = {}
    if not path:
        return out
    with open(path) as f:
        for line in f:
            body, _, why = line.partition('#')
            words = body.split()
            if words:
                out[tuple(words[:2])] = why.strip()
    return out


def named(names, pkg, test):
    top = test.split('/')[0]
    return (pkg, test) in names or (pkg, top) in names or (pkg,) in names


def main():
    args = sys.argv[1:]
    only = args[:1] == ['-only']
    if only:
        args = args[1:]
    if len(args) < 2:
        sys.exit(__doc__)
    host, hpkgs = results(args[0])
    burrow, bpkgs = results(args[1])
    names = skips(args[2] if len(args) > 2 else None)
    if not hpkgs:
        sys.exit('GO TESTS COMPARE FAIL: no host results in ' + args[0])
    if not bpkgs:
        sys.exit('GO TESTS COMPARE FAIL: no Burrow results in ' + args[1])
    bad, excused, mended, compared = [], 0, [], 0
    for (pkg, test), act in sorted(host.items()):
        if act != 'pass' or (only and pkg not in bpkgs):
            continue
        compared += 1
        got = burrow.get((pkg, test), 'missing (package ' + bpkgs.get(pkg, 'not run') + ')')
        if got == 'pass':
            if (pkg, test) in names or (pkg, test.split('/')[0]) in names:
                mended.append(pkg + ' ' + test)
            continue
        if named(names, pkg, test):
            excused += 1
            continue
        bad.append('%s %s: %s' % (pkg, test, got))
    for m in mended:
        print('go tests compare: passes again, take it out of skips.txt: ' + m)
    for b in bad:
        print('GO TESTS COMPARE: ' + b)
    if bad:
        sys.exit('GO TESTS COMPARE FAIL (%d of %d host passes differ, not named in skips.txt)'
                 % (len(bad), compared))
    print('GO TESTS COMPARE PASS (%d host passes in %d packages, %d named in skips.txt)'
          % (compared, len({p for p, _ in host if not only or p in bpkgs}), excused))


main()
