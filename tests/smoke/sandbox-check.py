#!/usr/bin/env python3
"""sandbox-check.py - the M38 demo's refusals as the other machine holds
them (W38-S07, tests/smoke/sandbox-demo.sh): auditverify passes the
collector's copy with the verifier's key, and the copy has a record of
each refusal with who was refused: the CGI's shell and socket (pledge
records, www's), its read of /etc/shadow (the permission bits, the demo's
sandbox-dac rule) and of /srv/notes.txt (a Landlock record), scload's
refused probes under Docker's profile (seccomp records, logged), and the
root ssh session's clock (the sandbox-cap rule: euid 0 without
CAP_SYS_TIME). The host's own view (the CGI's page, the session) is in
<host-dir>, checked by sandbox-host.py already; this prints what each
record says. Prints "SANDBOX DEMO PASS ..." or exits with
"SANDBOX DEMO FAIL: ...".
Usage: sandbox-check.py <auditverify> <private-key> <received.log> <host-dir>
Never changes a file it is given."""
import json
import os
import subprocess
import sys

verify, key, received, host_dir = sys.argv[1:5]
WWW, ROOT = 80, 0
EXECVE, SOCKET, REBOOT, MOUNT = 59, 41, 169, 165


def fail(msg):
    sys.exit('SANDBOX DEMO FAIL: ' + msg)


if not os.path.exists(received):
    fail('the collector received nothing (%s)' % received)
r = subprocess.run([verify, '-key', key, os.path.basename(received)], cwd=os.path.dirname(received),
                   capture_output=True, text=True)
if r.returncode != 0 or 'sealed' not in r.stdout or 'UNSEALED' in r.stdout:
    fail('auditverify on the collector\'s copy: ' + r.stdout + r.stderr)
print('SANDBOX DEMO PASS (the collector\'s copy: %s)' % r.stdout.strip())
recs = [json.loads(l) for l in open(received, 'rb').read().split(b'\n') if l.strip()]


def subj(rec):
    return rec.get('subj') or {}


def by(typ, uid=None, euid=None, **want):
    def m(rec):
        if rec.get('type') != typ:
            return False
        s = subj(rec)
        if uid is not None and s.get('uid') != uid or euid is not None and s.get('euid') != euid:
            return False
        return all(rec.get(k) == v for k, v in want.items())
    return m


def call(key, **want):
    def m(rec):
        if rec.get('type') != 'syscall' or key not in (rec.get('key') or []):
            return False
        s = subj(rec)
        return all((s.get(k) if k in s else rec.get(k)) == v for k, v in want.items())
    return m


items = [
    ('the CGI\'s shell refused by pledge (www)', by('pledge', uid=WWW, syscall=EXECVE)),
    ('the CGI\'s /etc/shadow refused by the permission bits (www)', call('sandbox-dac', uid=WWW, path='/etc/shadow')),
    ('the CGI\'s /srv/notes.txt refused by httpd\'s Landlock domain (www)', by('landlock', uid=WWW, path='/srv/notes.txt')),
    ('the CGI\'s socket refused by pledge (www)', by('pledge', uid=WWW, syscall=SOCKET)),
    ('scload\'s reboot refused by Docker\'s profile (root)', by('seccomp', uid=ROOT, syscall=REBOOT)),
    ('scload\'s mount refused by Docker\'s profile (root)', by('seccomp', uid=ROOT, syscall=MOUNT)),
    ('the ssh session\'s clock refused, CAP_SYS_TIME dropped (euid 0)', call('sandbox-cap', euid=ROOT)),
]
missing = []
for name, match in items:
    hit = next((rec for rec in recs if match(rec)), None)
    if hit is None:
        missing.append(name)
        print('SANDBOX DEMO MISS %s' % name)
        continue
    s = subj(hit)
    print('SANDBOX DEMO ok   %s: %s pid %s comm %s exe %s' % (name, hit.get('type'), s.get('pid'), s.get('comm'), s.get('exe')))
if missing:
    fail('%d of %d refusals have no record in the collector\'s copy (%d records)' % (len(missing), len(items), len(recs)))
for f in ('cgi.txt', 'ssh.txt'):
    if not os.path.exists(os.path.join(host_dir, f)):
        fail('the host saved no %s' % f)
print('SANDBOX DEMO PASS (%d refusals recorded with their subjects; %d records shipped)' % (len(items), len(recs)))
