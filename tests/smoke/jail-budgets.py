#!/usr/bin/env python3
"""jail-budgets.py - what a jail costs (W39-S08, make jail-bench): reads
user/lat's two runs from one boot's serial log, outside a jail and inside
one with every namespace and a cgroup, and the time of five jail runs of
busybox true, and holds them to M39's budgets. A jail changes the views a
call reads (its pid namespace's numbers, its network stack, its mount
view) and charges its cgroup, so getpid inside stays within 20% (plus 0.5
us) of outside and the ping-pongs within 40% (their noise in one boot,
W38-S07); a jail's start (cgroup, namespaces, pivot_root, its init) has a
budget per ACCEL. Usage: jail-budgets.py <smoke-jail-bench.log> [accel]
Docs: docs/04-plan/waves/WAVE-39-jails.md (S08)."""
import re
import sys

NAMES = ('getpid', 'clock', 'pipe', 'futex', 'socketpair', 'tcp')
SLACK, SLACK_US, PING_SLACK = 1.20, 0.5, 1.40
START_S = {'kvm': 0.5, 'tcg': 3.0}  # one jail run of busybox true

log = open(sys.argv[1], errors='replace').read()
accel = sys.argv[2] if len(sys.argv) > 2 else 'tcg'
runs = log.split('lat: ok')[:-1]
if len(runs) != 2:
    sys.exit('JAIL BENCH FAIL: %d runs of lat in the log, want 2' % len(runs))
vals = []
for text in runs:
    v = {}
    for name in NAMES:
        m = list(re.finditer(r'^lat: %s ([0-9.]+) us' % name, text, re.M))
        v[name] = float(m[-1].group(1)) if m else None
    vals.append(v)
failed = False


def check(ok, what):
    global failed
    failed |= not ok
    print('JAIL BENCH %s %s' % ('ok   ' if ok else 'MISS ', what))


for run, v in zip(('outside', 'in a jail'), vals):
    print('JAIL BENCH      %-10s ' % run + ' '.join('%s %s' % (k, '-' if x is None else '%.2f' % x) for k, x in v.items()))
out, jail = vals
for name in NAMES:
    slack, extra = (SLACK, SLACK_US) if name in ('getpid', 'clock') else (PING_SLACK, 0)
    a, b = jail[name], out[name]
    check(None not in (a, b) and a <= b * slack + extra, 'in a jail: %s %s us, outside %s' % (name, a, b))
m = re.search(r'^jail five runs ([0-9.]+) ([0-9.]+) se', log, re.M)
each = (float(m.group(2)) - float(m.group(1))) / 5 if m else None
most = START_S.get(accel, START_S['tcg'])
check(each is not None and each < most, 'a jail run of true: %s s (under %g s, %s)' % (None if each is None else '%.3f' % each, most, accel))
sys.exit(1 if failed else 0)
