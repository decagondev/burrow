#!/usr/bin/env python3
"""audit-tamper.py - auditverify against tampered copies of a stored
audit log (W37-S04, tests/smoke/audit-store.sh): in the file with the
most lines, a record edited (its syscall number), one removed, and two
neighbours swapped, each in a copy of the whole log directory; auditverify
must refuse each and name the line where it went wrong, with why.
Usage: audit-tamper.py <auditverify> <private-key> <log-dir>
Never changes the log directory it is given."""
import os
import re
import shutil
import subprocess
import sys
import tempfile

verify, key, logdir = sys.argv[1:4]
names = sorted(os.listdir(logdir))
counts = {n: open(os.path.join(logdir, n), 'rb').read().count(b'\n') for n in names}
target = max(names, key=lambda n: counts[n])
lines = open(os.path.join(logdir, target), 'rb').read().split(b'\n')
if counts[target] < 12:
    sys.exit('AUDIT TAMPER FAIL: %s has %d lines, too few' % (target, counts[target]))
# a syscall record past the file's first lines
at = next(i for i in range(4, len(lines)) if b'"syscall":' in lines[i] and b'"type":"syscall"' in lines[i])


def edit(ls):
    ls[at] = re.sub(rb'"syscall":(\d+)', lambda m: b'"syscall":' + str(int(m.group(1)) + 1).encode(), ls[at], count=1)
    return ls


def remove(ls):
    return ls[:at] + ls[at + 1:]


def swap(ls):
    ls[at], ls[at + 1] = ls[at + 1], ls[at]
    return ls


failed = False
for name, change, why in [('an edit', edit, 'the record was changed'),
                          ('a removal', remove, 'removed or moved'),
                          ('a swap', swap, 'removed or moved')]:
    d = tempfile.mkdtemp()
    try:
        for n in names:
            shutil.copy(os.path.join(logdir, n), d)
        with open(os.path.join(d, target), 'wb') as f:
            f.write(b'\n'.join(change(list(lines))))
        r = subprocess.run([verify, '-key', key] + names, cwd=d, capture_output=True, text=True)
        want = '%s:%d:' % (target, at + 1)
        if r.returncode != 1 or want not in r.stdout or why not in r.stdout:
            print('AUDIT TAMPER FAIL: %s: want exit 1, %s and "%s"; got %d: %s%s' % (name, want, why, r.returncode, r.stdout, r.stderr))
            failed = True
        else:
            print('AUDIT TAMPER PASS (%s: %s)' % (name, r.stdout.strip()))
    finally:
        shutil.rmtree(d)
sys.exit(1 if failed else 0)
