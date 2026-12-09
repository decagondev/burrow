#!/usr/bin/env python3
"""compare.py - bash's own tests on Burrow against the host's run (W46-S02).

Usage: tests/bash/compare.py <host-out-dir> <burrow-out-dir> <skips.txt>

Each directory is tests/bash/run-tests.sh's <work>/out: a file per run-*
script with its output (bash's diff against the .right file, empty when it
matches), <script>.exit, and .work naming the work directory, the helpers'
directory and the bash under test, which are masked, as are the process
numbers in job messages. A script whose output and exit status are the
host's is the same; one that differs fails unless tests/bash/skips.txt
names it ("run-x  why"). A named script that now matches is reported, so
the list shrinks. Prints one line per difference and a summary, exits 1 on
any unnamed difference or a script missing on Burrow.
Docs: docs/04-plan/waves/WAVE-46-bash-gnu.md (S02).
"""
import os
import re
import sys

JOB = re.compile(r'(\s)\d+(\s+(?:Done|Running|Stopped|Terminated|Killed|Hangup|Interrupt|Quit|'
                 r'Aborted|Broken pipe|Segmentation fault|Arithmetic exception|Exit \d+)\b)')


def read_run(d):
    """{script: (exit, normalised output)} of one run's out directory."""
    with open(os.path.join(d, '.work')) as f:
        masks = [m for m in f.read().splitlines() if m]
    out = {}
    for name in sorted(os.listdir(d)):
        if not name.startswith('run-') or name.endswith('.exit'):
            continue
        with open(os.path.join(d, name), errors='replace') as f:
            text = f.read()
        for i, m in enumerate(masks):
            text = text.replace(m, f'@PATH{i}@')
        text = JOB.sub(r'\1@PID@\2', text)
        try:
            with open(os.path.join(d, name + '.exit')) as f:
                code = f.read().strip()
        except OSError:
            code = 'none'
        out[name] = (code, text)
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


def main():
    if len(sys.argv) != 4:
        sys.exit(__doc__.split('\n\n')[1])
    host, burrow = read_run(sys.argv[1]), read_run(sys.argv[2])
    skips = read_skips(sys.argv[3])
    bad = named = 0
    for name in sorted(host):
        if name not in burrow:
            print(f'BASH TESTS: {name} did not run on Burrow')
            bad += 1
            continue
        same = host[name] == burrow[name]
        if same and name in skips:
            print(f'BASH TESTS: {name} is named in skips.txt but now matches the host: take it out')
        elif not same and name in skips:
            named += 1
        elif not same:
            print(f'BASH TESTS: {name} differs (exit {host[name][0]} on the host, {burrow[name][0]} on Burrow)')
            bad += 1
    print(f'BASH TESTS {"PASS" if not bad else "FAIL"}: {len(host) - bad - named} of {len(host)} scripts '
          f'as on the host, {named} named in skips.txt, {bad} differing')
    sys.exit(1 if bad else 0)


if __name__ == '__main__':
    main()
