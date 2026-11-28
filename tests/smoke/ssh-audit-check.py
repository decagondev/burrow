#!/usr/bin/env python3
"""ssh-audit-check.py - dropbear's user records after make ssh-smoke
(W37-S06): the audit log on the test root holds USER_AUTH and USER_LOGIN
records from /opt/net/bin/dropbear for burrow's password login, its
public-key login and the wrong password, each with the client's address,
and auditverify passes the log.
Usage: ssh-audit-check.py <auditverify> <log-dir>
Never changes a file."""
import json
import os
import subprocess
import sys

verify, logdir = sys.argv[1:3]
names = sorted((n for n in os.listdir(logdir) if n != 'audit.log'), reverse=True) + ['audit.log']
r = subprocess.run([verify] + names, cwd=logdir, capture_output=True, text=True)
if r.returncode != 0:
    sys.exit('SSH AUDIT FAIL: auditverify refuses the log: ' + r.stdout + r.stderr)
msgs = []
for n in names:
    for line in open(os.path.join(logdir, n), 'rb').read().split(b'\n'):
        try:
            rec = json.loads(line)
        except ValueError:
            continue  # a torn last line: auditverify said so
        if rec.get('type') == 'user' and rec.get('msg', {}).get('exe') == '/opt/net/bin/dropbear':
            msgs.append((rec['user_type'], rec['msg']))
wants = [
    ('a password login', 'USER_LOGIN', 'password', 'success'),
    ('a public-key login', 'USER_LOGIN', 'pubkey', 'success'),
    ('the wrong password', 'USER_AUTH', 'password', 'failed'),
]
failed = False
for what, typ, how, res in wants:
    # USER_LOGIN says op=login; the USER_AUTH beside it says how
    auth = [m for t, m in msgs if t == 'USER_AUTH' and m.get('op') == how and m.get('res') == res and m.get('acct') == 'burrow']
    login = [m for t, m in msgs if t == typ and m.get('res') == res and m.get('acct') == 'burrow' and m.get('addr')]
    if not auth or not login:
        print('SSH AUDIT FAIL: no record of %s (dropbear wrote: %s)' % (what, msgs))
        failed = True
if failed:
    sys.exit(1)
print('SSH AUDIT PASS (%d records from dropbear: password and key logins and a wrong password, with addresses)' % len(msgs))
