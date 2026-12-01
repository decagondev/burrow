#!/usr/bin/env python3
"""compare.py - the runtime spec's validation results on Burrow (W41-S05,
make oci-smoke): reads the "oci: <name>: ..." lines tests/oci/run.sh
prints into the serial log, and wants every test case to pass unless
tests/oci/skips.txt names it ("<name> <n>" for one case, "<name> *" for a
whole program, each with a reason after "#"). A program that printed no
plan and exited 0 passed as one case (util.Fatal exits 1); one that printed
no plan otherwise, or ended by a timeout, failed as a whole. Skips that now pass are
listed, so the file can shrink. Never passes a log without "oci: all done".
Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S05).

Usage: compare.py <serial-log> <skips.txt>"""
import re
import sys

LINE = re.compile(r'oci: ([\w-]+): (.*)$')
EXIT = re.compile(r'exit \d+$')
CASE = re.compile(r'(not ok|ok) (\d+)\b ?-? ?(.*)$')


def results(log):
    progs, done = {}, False
    for raw in open(log, encoding='utf-8', errors='replace'):
        raw = raw.rstrip('\r\n')
        if raw.endswith('oci: all done'):
            done = True
        m = LINE.search(raw)
        if not m:
            continue
        name, rest = m.groups()
        p = progs.setdefault(name, {'cases': {}, 'plan': False, 'exit': None})
        if rest.startswith('1..'):
            p['plan'] = True
        elif EXIT.match(rest):  # run.sh's own line; a diagnostic may say "exit status 1"
            p['exit'] = int(rest[5:])
        else:
            c = CASE.match(rest)
            if c:
                skipped = '# SKIP' in rest.upper()
                p['cases'][int(c.group(2))] = (c.group(1) == 'ok' or skipped, c.group(3))
    return progs, done


def skips(path):
    out = {}
    for line in open(path, encoding='utf-8'):
        body = line.split('#', 1)[0].split()
        if len(body) == 2:
            out[(body[0], body[1])] = line.strip()
    return out


def main():
    progs, done = results(sys.argv[1])
    allowed = skips(sys.argv[2])
    if not done or not progs:
        print('OCI FAIL: no "oci: all done" in %s' % sys.argv[1])
        return 1
    bad, used, passed, total = [], set(), 0, 0
    for name, p in sorted(progs.items()):
        whole = (name, '*') in allowed
        if not p['plan'] and not p['cases'] and p['exit'] == 0:
            passed, total = passed + 1, total + 1  # the _fail programs and process_rlimits say nothing when they pass
            continue
        if not p['plan'] or p['exit'] in (124, 137, None):
            if whole:
                used.add((name, '*'))
            else:
                bad.append('%s: no plan or timed out (exit %s)' % (name, p['exit']))
            continue
        for n, (ok, desc) in sorted(p['cases'].items()):
            total += 1
            key = (name, str(n))
            if ok:
                passed += 1
                if key in allowed:
                    print('OCI NOTE: %s %d passes now: %s' % (name, n, allowed[key]))
                continue
            if whole or key in allowed:
                used.add((name, '*') if whole else key)
                continue
            bad.append('%s %d: %s' % (name, n, desc))
    for b in bad:
        print('OCI FAIL: ' + b)
    print('OCI: %d programs, %d of %d cases pass, %d named in skips.txt, %d unexpected failures'
          % (len(progs), passed, total, len(used), len(bad)))
    if bad:
        return 1
    print('OCI PASS')
    return 0


if __name__ == '__main__':
    sys.exit(main())
