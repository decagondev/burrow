#!/usr/bin/env python3
"""audit-check.py - the M37 demo's record as the other machine holds it
(W37-S07, tests/smoke/audit-demo.sh): auditverify passes the collector's
copy with the verifier's key (sealed, both boots' chains); it holds the
disk's log byte for byte; it has a record of each item PCI DSS 10.2.1.1
-10.2.1.7 and the STIG's audit rules list, each with who did it; and a
tampered copy of it is refused at the line that was changed
(tests/smoke/audit-tamper.py).
Usage: audit-check.py <auditverify> <private-key> <received.log> <disk-log-dir>
Never changes a file it is given."""
import json
import os
import shutil
import subprocess
import sys
import tempfile

verify, key, received, disk_dir = sys.argv[1:5]


def fail(msg):
    sys.exit('AUDIT DEMO FAIL: ' + msg)


r = subprocess.run([verify, '-key', key, os.path.basename(received)], cwd=os.path.dirname(received),
                   capture_output=True, text=True)
if r.returncode != 0 or 'sealed' not in r.stdout or 'UNSEALED' in r.stdout:
    fail('auditverify on the collector\'s copy: ' + r.stdout + r.stderr)
print('AUDIT DEMO PASS (the collector\'s copy: %s)' % r.stdout.strip())

got = [l for l in open(received, 'rb').read().split(b'\n') if l]
names = sorted((n for n in os.listdir(disk_dir) if n != 'audit.log'), reverse=True) + ['audit.log']
disk = []
for n in names:
    disk += [l for l in open(os.path.join(disk_dir, n), 'rb').read().split(b'\n')[:-1] if l]
if got != disk[:len(got)] or len(got) < len(disk) - 8:
    fail('the collector\'s %d lines are not the disk\'s first lines (%d on the disk)' % (len(got), len(disk)))
recs = [json.loads(l) for l in got]


def subj(rec):
    return rec.get('subj') or {}


def call(key, **want):
    def m(rec):
        if rec.get('type') != 'syscall' or key not in (rec.get('key') or []):
            return False
        s = subj(rec)
        return all((s.get(k) if k in s else rec.get(k)) == v for k, v in want.items())
    return m


def user(typ, **msg):
    return lambda rec: rec.get('type') == 'user' and rec.get('user_type') == typ and \
        all((rec.get('msg') or {}).get(k) == v for k, v in msg.items())


def config(line, **want):
    return lambda rec: rec.get('type') == 'audit' and rec.get('op') == 'config' and rec.get('line') == line and \
        all((subj(rec).get(k) if k in ('uid', 'auid', 'euid') else rec.get(k)) == v for k, v in want.items())


B, ROOT = 1000, 0  # burrow; root
items = [
    ('10.2.1.1 burrow read the cardholder data', call('10.2.1.1-cardholder', uid=B, auid=B, path='/srv/cardholder/pans.txt')),
    ('10.2.1.2 an admin\'s command (euid 0, burrow\'s login)', call('10.2.2-root-commands', euid=ROOT, auid=B)),
    ('10.2.1.3 the audit trail read', call('10.2.3-access-audit-trail', auid=B)),
    # alice is not yet a user: busybox login names an unknown account UNKNOWN
    ('10.2.1.4 a failed login', user('USER_LOGIN', acct='UNKNOWN', res='failed')),
    ('10.2.1.4 burrow refused /etc/shadow', call('10.2.4-failed-access', uid=B, auid=B, result=-13, path='/etc/shadow')),
    ('10.2.1.5 burrow\'s su to root', user('USER_AUTH', op='su', acct='root', res='success')),
    ('10.2.1.5 a set*id by su', call('10.2.5.b-elevated-privs-setuid', auid=B)),
    ('10.2.1.5 alice added to /etc/passwd', call('10.2.5.c-accounts', auid=B)),
    ('10.2.1.5 alice\'s password set', user('USER_CHAUTHTOK', acct='alice', res='success')),
    ('10.2.1.6 audit paused', config('-e 0', auid=B, enabled=0)),
    ('10.2.1.6 audit resumed', config('-e 1', auid=B, enabled=1)),
    ('10.2.1.6 the rules locked', config('-e 2', auid=B, enabled=2)),
    ('10.2.1.6 -D refused while locked', lambda rec: config('-D', auid=B)(rec) and 'locked' in rec.get('error', '')),
    ('10.2.1.7 a system object made', call('10.2.7-create', auid=B)),
    ('10.2.1.7 a system object removed', call('10.2.7-remove', auid=B)),
    ('10.4.2 the clock set by ntpd', call('10.4.2b-time-data-changes', euid=ROOT)),
    ('STIG a set-user-id run (su)', lambda rec: rec.get('type') == 'syscall' and rec.get('syscall') == 59 and
     subj(rec).get('uid') == B and subj(rec).get('euid') == ROOT and rec.get('result') == 0),
    ('STIG chmod and chown', call('perm_mod', auid=B)),
    ('a restart', lambda rec: rec.get('type') == 'power' and rec.get('cmd') == '0x1234567'),
]
failed = False
for what, match in items:
    if not any(match(rec) for rec in recs):
        print('AUDIT DEMO FAIL: no record of %s' % what)
        failed = True
starts = [rec for rec in recs if rec.get('type') == 'audit' and rec.get('op') == 'start']
if len(starts) < 2:
    print('AUDIT DEMO FAIL: %d start records, want one per boot' % len(starts))
    failed = True
if failed:
    sys.exit(1)
print('AUDIT DEMO PASS (%d records: PCI DSS 10.2.1.1-10.2.1.7, 10.4.2 and the STIG\'s items, each with its subject; %d boots)'
      % (len(recs), len(starts)))

# a tampered copy of the collector's record is named at its line
tmp = tempfile.mkdtemp()
try:
    shutil.copy(received, os.path.join(tmp, 'audit.log'))
    t = subprocess.run([sys.executable, os.path.join(os.path.dirname(os.path.abspath(__file__)), 'audit-tamper.py'), verify, key, tmp],
                       capture_output=True, text=True)
    print(t.stdout.strip())
    if t.returncode != 0:
        fail('tampered copies: ' + t.stdout + t.stderr)
finally:
    shutil.rmtree(tmp)
