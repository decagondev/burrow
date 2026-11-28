#!/usr/bin/env python3
"""unix-audit-check.py - the M19 demo's audit log after its two boots
(W37-S06, make unix-smoke): auditverify passes it, and it holds what
PCI DSS 10.2.1 asks of those sessions: su to root by burrow (USER_AUTH,
USER_START), root changing alice's password (USER_CHAUTHTOK), alice's
failed login and her login (USER_LOGIN, the second with her login uid on
the records after it), her refused opendir of burrow's home (the exit
rule on EACCES) and her connect refused by the deny rule root put in
/etc/audit/audit.rules, each with who did it.
Usage: unix-audit-check.py <auditverify> <log-dir>
Never changes a file."""
import json
import os
import subprocess
import sys

verify, logdir = sys.argv[1:3]
names = sorted((n for n in os.listdir(logdir) if n != 'audit.log'), reverse=True) + ['audit.log']
r = subprocess.run([verify] + names, cwd=logdir, capture_output=True, text=True)
if r.returncode != 0:
    sys.exit('UNIX AUDIT FAIL: auditverify refuses the log: ' + r.stdout + r.stderr)
recs = []
for n in names:
    for line in open(os.path.join(logdir, n), 'rb').read().split(b'\n'):
        if line:
            try:
                recs.append(json.loads(line))
            except ValueError:
                pass  # a torn last line: auditverify said so


def user(typ, **msg):
    return lambda rec: rec.get('type') == 'user' and rec.get('user_type') == typ and \
        all(rec.get('msg', {}).get(k) == v for k, v in msg.items())


def call(nrs, result, key, uid):
    return lambda rec: rec.get('type') == 'syscall' and rec.get('syscall') in nrs and rec.get('result') == result \
        and rec.get('key') == [key] and rec['subj']['uid'] == uid and rec['subj']['auid'] == uid


wants = [
    ('burrow became root with su', user('USER_AUTH', op='su', acct='root', res='success'), lambda s: s['uid'] == 1000 and s['euid'] == 0),
    ('su started root\'s shell', user('USER_START', op='su', acct='root', res='success'), lambda s: s['uid'] == 1000),
    ('root changed alice\'s password', user('USER_CHAUTHTOK', acct='alice', res='success'), lambda s: s['uid'] == 0 and s['auid'] == 1000),
    ('alice\'s failed login', user('USER_LOGIN', acct='alice', res='failed'), lambda s: s['uid'] == 0),
    ('alice logged in', user('USER_LOGIN', acct='alice', res='success'), lambda s: s['auid'] == 1001),
    ('alice refused burrow\'s home', call((2, 257), -13, 'access', 1001), lambda s: True),
    ('alice\'s connect denied by the rule', call((42,), -13, 'net-deny', 1001), lambda s: True),
]
failed = False
for what, match, subj in wants:
    got = [rec for rec in recs if match(rec)]
    if not got or not subj(got[0].get('subj', {})):
        print('UNIX AUDIT FAIL: no record of %s%s' % (what, (' with the right subject: %s' % got[0].get('subj')) if got else ''))
        failed = True
deny = [rec for rec in recs if rec.get('syscall') == 42 and rec.get('key') == ['net-deny']]
if deny and deny[0].get('action') != 'deny':
    print('UNIX AUDIT FAIL: the connect record does not say the rule denied it: %s' % deny[0])
    failed = True
if failed:
    sys.exit(1)
print('UNIX AUDIT PASS (%s; su, passwd, a failed and a good login, a refused open and a denied connect, each with its subject)' % r.stdout.strip())
