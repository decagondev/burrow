#!/usr/bin/env python3
"""compare.py - a GNU package's own tests on Burrow against the host's run (W46-S04).

Usage: tests/gnu/compare.py [-root] <label> <host-out-dir> <burrow-out-dir> <skips.txt>

Each directory is a runner's <work>/out (tests/gnu/run-coreutils.sh, run-gnu.sh): a
<name>.exit per test with its exit status, 0 for a pass, 77 a skip, 99 a
hard error, 124 killed by the time limit, anything else a failure, beside
the test's <name>.log. Every test that passes on the host must pass on
Burrow unless <skips.txt> names it ("name  why"); a named test that passes
is reported, so the list shrinks. Tests that skip or fail on the host ask
nothing of Burrow but are counted. With -root (the root-only tests, which
the host cannot run: no sudo, and nobody is unmapped in a user namespace)
every test must pass or skip on Burrow unless named, and each skip's reason
is listed. Prints one line per unnamed difference
and a summary, exits 1 on any, or on a host pass that did not run on Burrow.
Docs: docs/04-plan/waves/WAVE-46-bash-gnu.md (S04).
"""
import os
import sys


def read_run(d):
    """{test: exit status as a string} of one run's out directory."""
    out = {}
    for name in sorted(os.listdir(d)):
        if name.endswith('.exit'):
            with open(os.path.join(d, name)) as f:
                out[name[:-len('.exit')]] = f.read().strip()
    return out


def read_skips(path):
    skips = {}
    with open(path) as f:
        for line in f:
            line = line.split('#', 1)[0].strip()
            if line:
                name, _, why = line.partition(' ')
                skips[name] = why.strip()
    return skips


def kind(code):
    return {'0': 'pass', '77': 'skip', '99': 'hard error', '124': 'killed'}.get(code, f'fail ({code})')


def root_check(label, host, burrow, skips, burrow_dir):
    bad = named = 0
    for name in sorted(host):
        got = burrow.get(name)
        if got == '77':
            with open(os.path.join(burrow_dir, name + '.log'), errors='replace') as f:
                last = (f.read().strip().splitlines() or [''])[-1]
            print(f'{label} TESTS: {name} skips on Burrow: {last}')
        if got in ('0', '77'):
            if name in skips:
                print(f'{label} TESTS: {name} is named in skips.txt but passes or skips now: take it out')
        elif name in skips:
            named += 1
        else:
            print(f'{label} TESTS: {name} {"did not run" if got is None else kind(got)} on Burrow')
            bad += 1
    p = sum(1 for n in host if burrow.get(n) == '0')
    s = sum(1 for n in host if burrow.get(n) == '77')
    print(f'{label} TESTS {"PASS" if not bad else "FAIL"}: {p} of {len(host)} pass on Burrow as root, {s} skip, '
          f'{named} named in skips.txt, {bad} failing')
    return 1 if bad else 0


def main():
    args = sys.argv[1:]
    root = args[:1] == ['-root']
    if root:
        args = args[1:]
    if len(args) != 4:
        sys.exit(__doc__.split('\n\n')[1])
    label = args[0]
    host, burrow = read_run(args[1]), read_run(args[2])
    skips = read_skips(args[3])
    if root:
        sys.exit(root_check(label, host, burrow, skips, args[2]))
    bad = named = passed = 0
    for name in sorted(host):
        if host[name] != '0':
            continue
        got = burrow.get(name)
        if got == '0':
            passed += 1
            if name in skips:
                print(f'{label} TESTS: {name} is named in skips.txt but passes now: take it out')
        elif name in skips:
            named += 1
        else:
            print(f'{label} TESTS: {name} passes on the host, '
                  f'{"did not run" if got is None else kind(got)} on Burrow')
            bad += 1
    hp = sum(1 for c in host.values() if c == '0')
    hs = sum(1 for c in host.values() if c == '77')
    bonus = sum(1 for n, c in burrow.items() if c == '0' and host.get(n, '0') != '0')
    print(f'{label} TESTS {"PASS" if not bad else "FAIL"}: {passed} of the host\'s {hp} passes pass on Burrow, '
          f'{named} named in skips.txt, {bad} differing ({len(host)} tests, {hs} skipped on the host; '
          f'{bonus} pass only on Burrow)')
    sys.exit(1 if bad else 0)


if __name__ == '__main__':
    main()
