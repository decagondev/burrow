#!/usr/bin/env python3
"""man-lint.py - scripts/man-lint.py refuses what it should (W58-S02): a
good page passes, and a dead reference, a stray "Linux", a missing section,
a TODO, a wrong .Dt and an allowance nobody uses each fail with their own
line, and so does the real manual with a device's page gone, a karg left out
or a program of Burrow's own without a page (W58-S06). Works in a temporary directory. Docs: docs/man/README.md."""
import os
import shutil
import subprocess
import sys
import tempfile

LINT = os.path.join(os.path.dirname(os.path.abspath(__file__)), '../../scripts/man-lint.py')
GOOD = '''.Dd January 1, 2030
.Dt DIG 2
.Os
.Sh NAME
.Nm dig
.Nd make a hole
.Sh SYNOPSIS
.Fn dig void
.Sh DESCRIPTION
Digs.
.Sh RETURN VALUES
.Rv -std
.Sh SEE ALSO
.Xr dig 2
.Sh STANDARDS
Not on Linux.
.Sh HISTORY
In Burrow since W1.
'''
CASES = [  # what, from, to, the line wanted ('' for a pass)
    ('a good page', '', '', ''),
    ('a dead reference', 'Xr dig 2', 'Xr spade 8', 'no page spade(8)'),
    ('a stray Linux', 'Digs.', 'Digs as Linux does.', '"Linux" outside STANDARDS'),
    ('a missing section', '.Sh RETURN VALUES\n.Rv -std\n', '', 'no section RETURN VALUES'),
    ('a TODO', 'Digs.', 'TODO', 'TODO'),
    ('another name', '.Dt DIG 2', '.Dt HOLE 2', '.Dt is not'),
    ('no wave', 'since W1.', 'of late.', 'HISTORY does not say'),
]


def lint(text, allow=''):
    with tempfile.TemporaryDirectory() as d:
        top = os.path.join(d, 'man')
        os.makedirs(os.path.join(top, 'man2'))
        for name, body in (('man2/dig.2', text), ('linux-allowed.txt', allow)):
            with open(os.path.join(top, name), 'w') as f:
                f.write(body)
        r = subprocess.run([sys.executable, LINT, top], capture_output=True, text=True)
        return r.returncode, r.stdout + r.stderr


for what, old, new, want in CASES:
    rc, out = lint(GOOD.replace(old, new) if old else GOOD)
    if (rc != 0) != bool(want) or want not in out:
        sys.exit('MAN LINT FAIL: %s: exit %d, wanted %r in:\n%s' % (what, rc, want, out))
rc, out = lint(GOOD, 'man2/dig.2 | gone | no reason\n')
if rc == 0 or 'any more' not in out:
    sys.exit('MAN LINT FAIL: an unused allowance passed')
rc, out = lint(GOOD.replace('Digs.', 'Digs as Linux does.'), 'man2/dig.2 | as Linux does | a reason\n')
if rc:
    sys.exit('MAN LINT FAIL: an allowed line was refused:\n' + out)
REPO = os.path.join(os.path.dirname(LINT), '..')
GONE = [  # a page of the real manual, what goes from it ('': the page), the line wanted
    ('man4/lattrace.4', '', 'no word of the device /dev/lattrace'),
    ('man7/kargs.7', 'norandmaps', 'no word of the karg norandmaps'),
    ('man5/svc.conf.5', '.It Li needs', 'no word of the setting needs'),
    ('man8/jail.8', '', "no page for Burrow's own program jail"),
]
with tempfile.TemporaryDirectory() as d:
    for folder in ('kernel', 'nucleus', 'user'):
        os.symlink(os.path.abspath(os.path.join(REPO, folder)), os.path.join(d, folder))
    top = os.path.join(d, 'docs/man')
    for page, text, want in GONE:
        shutil.copytree(os.path.join(REPO, 'docs/man'), top)
        path = os.path.join(top, page)
        if text:
            with open(path) as f:
                body = f.read()
            with open(path, 'w') as f:
                f.write(body.replace(text, ''))
        else:
            os.remove(path)
        out = subprocess.run([sys.executable, LINT, top], capture_output=True, text=True).stdout
        shutil.rmtree(top)
        if want not in out:
            sys.exit('MAN LINT FAIL: %s without %r: wanted %r in:\n%s' % (page, text, want, out))
print('MAN LINT CASES PASS (%d broken pages and %d gaps refused)' % (len(CASES), len(GONE)))
