#!/usr/bin/env python3
"""man-skeleton.py - start the page of a system call that has none (W58-S02):
its name, number and what POSIX_COVERAGE.md says about it as comments, and
the sections in their order, each waiting to be written from the call's
handler. The calls and their numbers come from the kernel's own tables
(kernel/proc's TestManualHasEveryCall). Calls named together share one page,
named after the first. Never writes over a page.

Usage (on Linux or WSL, from the repository's root):
    python3 scripts/man-skeleton.py <call>...   write docs/man/man2/<call>.2
Docs: docs/man/README.md, docs/04-plan/waves/WAVE-58-manual.md (S02).
"""
import datetime
import os
import re
import subprocess
import sys

MAN2 = 'docs/man/man2'
COVERAGE = 'docs/02-architecture/POSIX_COVERAGE.md'


def served():
    """{name: number} of the calls the kernel serves."""
    out = subprocess.run(['go', 'test', './proc', '-count=1', '-v', '-run', 'TestManualHasEveryCall'],
                         cwd='kernel', env=dict(os.environ, MAN_CALLS='1'), capture_output=True, text=True).stdout
    calls = {n: int(nr) for nr, n in re.findall(r'^call: (\d+) (\w+)$', out, re.M)}
    if not calls:
        sys.exit('man-skeleton: kernel/proc named no calls:\n' + out[-2000:])
    return calls


def coverage():
    """{name: its row's cells} of POSIX_COVERAGE.md."""
    rows = {}
    with open(COVERAGE, encoding='utf-8') as f:
        for line in f:
            if re.match(r'\| [0-9]', line):
                cells = [c.strip() for c in re.split(r'(?<!\\)\|', line)[1:-1]]
                for name in re.findall(r'`(\w+)`', cells[1]):
                    rows[name] = cells
    return rows


def skeleton(names, numbers, rows):
    out, seen = [], set()
    for n in names:
        out.append('.\\" %s is call %d' % (n, numbers[n]))
        row = rows.get(n)
        if row and row[0] not in seen:
            seen.add(row[0])
            out += ['.\\" %s, %s: %s' % (row[2], row[3], part) for part in row[4].split('; ')]
    since = rows[names[0]][3].split(',')[0] if names[0] in rows else 'W??'
    today = datetime.date.today()
    out += ['.Dd %s %d, %d' % (today.strftime('%B'), today.day, today.year), '.Dt %s 2' % names[0].upper(), '.Os',
            '.Sh NAME']
    out += ['.Nm %s%s' % (n, ' ,' if n != names[-1] else '') for n in names]
    out += ['.Nd TODO', '.Sh SYNOPSIS', '.In TODO.h']
    for n in names:
        out += ['.Ft int', '.Fn %s "TODO"' % n]
    out += ['.Sh DESCRIPTION', 'TODO', '.Sh RETURN VALUES', '.Rv -std', '.Sh ERRORS', '.Bl -tag -width Er',
            '.It Bq Er TODO', '.El', '.Sh SEE ALSO', '.Xr TODO 2', '.Sh STANDARDS', 'TODO', '.Sh HISTORY',
            'In Burrow since %s.' % since]
    return '\n'.join(out) + '\n'


def main():
    names = sys.argv[1:]
    if not names:
        sys.exit(__doc__)
    numbers, rows = served(), coverage()
    for n in names:
        if n not in numbers:
            sys.exit('man-skeleton: the kernel serves no %s' % n)
    path = os.path.join(MAN2, names[0] + '.2')
    if os.path.exists(path):
        sys.exit('man-skeleton: %s is there already' % path)
    with open(path, 'w', newline='\n', encoding='utf-8') as f:
        f.write(skeleton(names, numbers, rows))
    print('man-skeleton: %s: replace each TODO' % path)


if __name__ == '__main__':
    main()
