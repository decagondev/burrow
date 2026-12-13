#!/usr/bin/env python3
"""compare.py - W48-S03..S05: dotnet/runtime's library tests on Burrow
against the host.

Reads the xunit XML files tests/dotnet/run-tests.sh wrote (<project>.xml) in
the host's work folder (make dotnet-host-tests) and in Burrow's (make
dotnet-tests, read back from the root disk), and wants every test case that
passed on the host to pass on Burrow, unless tests/dotnet/skips.txt names
it (a line "<case> # reason"; a line ending in '*' names every case that
starts with it, for a whole class). An assembly with no XML on Burrow (it
crashed or ran out of time) fails every case it passed on the host. A
skips line whose cases all pass on Burrow is reported, so the list shrinks
as Burrow grows. Some cases are named by values made at run time (dates,
GUIDs, random arrays): a host pass whose exact name Burrow lacks counts
as passed if Burrow ran the same method (the name up to its first '(')
and none of that method's cases failed there. With --summary, prints the host's counts per assembly and
compares nothing. Never writes.
Usage: compare.py <host-work> <burrow-work> [skips.txt] [part-projects]
       compare.py --summary <host-work>
"""
import glob
import os
import sys
import xml.etree.ElementTree as ET


def cases(work):
    """{project: {case: result}} from every <project>.xml in work."""
    out = {}
    for path in sorted(glob.glob(os.path.join(work, '*.xml'))):
        proj = os.path.basename(path)[:-4]
        got = {}
        try:
            root = ET.parse(path).getroot()
        except ET.ParseError:
            out[proj] = got  # cut short: nothing it ran is known
            continue
        for t in root.iter('test'):
            got[t.get('name')] = t.get('result')
        out[proj] = got
    return out


def method(case):
    return case.split('(', 1)[0]


def ran_clean(mine):
    """{method: True if none of its cases failed} for one assembly."""
    out = {}
    for case, result in mine.items():
        m = method(case)
        out[m] = out.get(m, True) and result != 'Fail'
    return out


def skips(path):
    names, prefixes = set(), []
    if not path or not os.path.exists(path):
        return names, prefixes
    for line in open(path):
        name = line.split('#', 1)[0].strip()
        if name.endswith('*'):
            prefixes.append(name[:-1])
        elif name:
            names.add(name)
    return names, prefixes


def summary(work):
    total = {'Pass': 0, 'Fail': 0, 'Skip': 0}
    for proj, got in sorted(cases(work).items()):
        n = {k: sum(1 for r in got.values() if r == k) for k in total}
        for k in total:
            total[k] += n[k]
        print(f"{proj}: {n['Pass']} pass, {n['Fail']} fail, {n['Skip']} skip")
    print(f"total: {total['Pass']} pass, {total['Fail']} fail, {total['Skip']} skip")
    return 0


def main(argv):
    if argv[1:2] == ['--summary']:
        return summary(argv[2])
    host, burrow = cases(argv[1]), cases(argv[2])
    names, prefixes = skips(argv[3] if len(argv) > 3 else '')
    only = set(argv[4].split(',')) if len(argv) > 4 and argv[4] else None
    named = lambda c: c in names or any(c.startswith(p) for p in prefixes)
    bad, excused, fixed = [], 0, set()
    for proj, got in sorted(host.items()):
        if only is not None and proj not in only:
            continue
        mine = burrow.get(proj)
        if mine is None:
            print(f"dotnet compare: {proj}: no results on Burrow")
        clean = ran_clean(mine or {})
        for case, result in sorted(got.items()):
            if result != 'Pass':
                continue
            theirs = (mine or {}).get(case, 'missing')
            if theirs == 'missing' and clean.get(method(case)):
                continue  # named by run-time values: the method ran clean
            if theirs == 'Pass':
                if named(case):
                    fixed.add(case)
                continue
            if named(case):
                excused += 1
                continue
            bad.append(f"{proj}: {case}: {theirs}")
    for line in bad:
        print('DIFF ' + line)
    for case in sorted(fixed):
        print('NOW PASSES (drop from skips.txt) ' + case)
    passed = sum(1 for g in host.values() for r in g.values() if r == 'Pass')
    print(f"dotnet compare: {passed} host passes, {len(bad)} differ, {excused} named in skips.txt")
    return 1 if bad else 0


if __name__ == '__main__':
    sys.exit(main(sys.argv))
