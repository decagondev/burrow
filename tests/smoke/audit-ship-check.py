#!/usr/bin/env python3
"""audit-ship-check.py - what the collector received against Burrow's own
log (W37-S05, tests/smoke/audit-ship.sh): auditverify passes the
received lines as one file (each line's mac, the chain unbroken); every
line of the log on the disk from the first one the collector has up to
the last anchor is there, in order and byte for byte; the last anchor
names the last line received (its mac, the hash of its bytes); the first
connection was cut and the lines it lost came on the next; the restart
from the cursor sent nothing again.
Usage: audit-ship-check.py <auditverify> <private-key> <collector-dir> <disk-log-dir>
Never changes a file."""
import hashlib
import json
import os
import re
import subprocess
import sys

verify, key, col, disk_dir = sys.argv[1:5]


def fail(msg):
    sys.exit('AUDIT SHIP FAIL: ' + msg)


def lines(path):
    return [l for l in open(path, 'rb').read().split(b'\n') if l]


r = subprocess.run([verify, '-key', key, 'received.log'], cwd=col, capture_output=True, text=True)
if r.returncode != 0:
    fail('auditverify refuses what the collector received: ' + r.stdout + r.stderr)
print('AUDIT SHIP PASS (the collector\'s copy: %s)' % r.stdout.strip())

got = lines(os.path.join(col, 'received.log'))
names = sorted((n for n in os.listdir(disk_dir) if n != 'audit.log'), reverse=True) + ['audit.log']
disk = []
for n in names:
    b = open(os.path.join(disk_dir, n), 'rb').read()
    disk += [l for l in b.split(b'\n')[:-1] if l]  # a torn last line is not the log's yet
anchors = [json.loads(l) for l in open(os.path.join(col, 'anchors.jsonl'))]
if not anchors:
    fail('no anchor received')
last = anchors[-1]
macs = [json.loads(l)['mac'] for l in got]
if last['mac'] != macs[-1] or last['hash'] != hashlib.sha256(got[-1]).hexdigest():
    fail('the last anchor %s does not name the last line received (%s)' % (last, macs[-1]))
dmacs = [json.loads(l)['mac'] for l in disk]
if last['mac'] not in dmacs:
    fail('the last anchor\'s line is not in the log on the disk')
end = dmacs.index(last['mac']) + 1
if dmacs[0] not in macs:
    fail('the disk\'s oldest line never reached the collector')
start = macs.index(dmacs[0])
if got[start:] != disk[:end]:
    fail('the received lines from the disk\'s oldest to the last anchor are not the disk\'s (%d received, %d on the disk to the anchor)' % (len(got) - start, end))
print('AUDIT SHIP PASS (%d lines on the disk to the last anchor, all received byte for byte; anchor at %d lines)' % (end, last['lines']))

log = open(os.path.join(col, 'collector.log')).read()
m = re.search(r'conn 1: dropped after (\d+) lines', log)
conns = re.findall(r'conn (\d+): (\d+) new, (\d+) again', log)
if not m or len(conns) < 3:
    fail('want the first connection cut and three connections in all:\n' + log)
if int(conns[1][2]) == 0:
    fail('the second connection sent nothing again after the cut:\n' + log)
if int(conns[-1][2]) != 0:
    fail('the restart from the cursor sent %s lines again:\n%s' % (conns[-1][2], log))
print('AUDIT SHIP PASS (cut after %s lines, %s sent again on the next connection; the restart sent %s new, none again)' % (m.group(1), conns[1][2], conns[-1][1]))
