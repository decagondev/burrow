#!/usr/bin/env python3
"""pod-budgets.py - what a container costs (W41-S10, make pod-bench): reads
one boot's serial log (user/lat outside a container and inside one, five
runs of `podman run --rm alpine true`, 64 MiB written and read on the
overlay and on ext2), the host's five runs (podman with runc) and the
host's round trips to a published container and to a plain httpd, and
holds them to M41's budgets: a call inside within 20% (plus 0.5 us) of
outside and the ping-pongs within 40% (as a jail's, W39-S08); a run within
START_SHARE times the host's; the overlay's best of two runs within 50%
(plus 0.3 s) of ext2's; a published port's round trip within 50% (plus 2
ms) of a plain one.
Usage: pod-budgets.py <smoke-pod-bench.log> <host-runs.log> <host-trips.log> [accel]
Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S10)."""
import re
import sys

NAMES = ('getpid', 'clock', 'pipe', 'futex', 'socketpair', 'tcp')
SLACK, SLACK_US, PING_SLACK = 1.20, 0.5, 1.40
START_SHARE = {'kvm': 2.0, 'tcg': 40.0}  # KVM: 1.45 s against the host's 1.72 (W41-S10); TCG not yet measured
DISK_SLACK, DISK_S = 1.50, 0.3
PORT_SLACK, PORT_MS = 1.50, 2.0

log = open(sys.argv[1], errors='replace').read()
host_runs = open(sys.argv[2], errors='replace').read()
trips = open(sys.argv[3], errors='replace').read()
accel = sys.argv[4] if len(sys.argv) > 4 else 'tcg'
failed = False


def check(ok, what):
    global failed
    failed |= not ok
    print('POD BENCH %s %s' % ('ok   ' if ok else 'MISS ', what))


def span(text, what, n):
    m = re.search(r'^pod %s ((?:[0-9.]+ ){%d})se' % (what, n), text, re.M)
    return [float(x) for x in m.group(1).split()] if m else None


runs = log.split('lat: ok')[:-1]
if len(runs) != 2:
    sys.exit('POD BENCH FAIL: %d runs of lat in the log, want 2' % len(runs))
vals = []
for text in runs:
    v = {}
    for name in NAMES:
        m = list(re.finditer(r'^lat: %s ([0-9.]+) us' % name, text, re.M))
        v[name] = float(m[-1].group(1)) if m else None
    vals.append(v)
for run, v in zip(('outside', 'container'), vals):
    print('POD BENCH      %-10s ' % run + ' '.join('%s %s' % (k, '-' if x is None else '%.2f' % x) for k, x in v.items()))
out, box = vals
for name in NAMES:
    slack, extra = (SLACK, SLACK_US) if name in ('getpid', 'clock') else (PING_SLACK, 0)
    a, b = box[name], out[name]
    check(None not in (a, b) and a <= b * slack + extra, 'in a container: %s %s us, outside %s' % (name, a, b))

t, h = span(log, 'five runs', 2), span(host_runs, 'host five runs', 2)
each = (t[1] - t[0]) / 5 if t else None
host = (h[1] - h[0]) / 5 if h else None
share = START_SHARE.get(accel, START_SHARE['tcg'])
check(None not in (each, host) and each <= host * share,
      'a run of alpine true: %s s, the host %s s (at most %gx, %s)' %
      (None if each is None else '%.3f' % each, None if host is None else '%.3f' % host, share, accel))


def spans(text, what):
    """Every 'pod <what> a b c seconds' line's times."""
    return [[float(x) for x in m.group(1).split()] for m in re.finditer(r'^pod %s ((?:[0-9.]+ ){3})se' % what, text, re.M)]


o, e = spans(log, 'overlay'), spans(log, 'ext2')
if not (o and e):
    check(False, 'no overlay or ext2 times in the log')
else:
    for i, what in ((0, 'write'), (1, 'read')):  # the best of each: one boot's disk moves 2x between runs
        a, b = min(t[i + 1] - t[i] for t in o), min(t[i + 1] - t[i] for t in e)
        check(a <= b * DISK_SLACK + DISK_S, '64 MiB %s (best of %d): overlay %.2f s, ext2 %.2f s' % (what, len(o), a, b))

m = re.search(r'^pod round trip container ([0-9.]+) plain ([0-9.]+) ms', trips, re.M)
check(m is not None and float(m.group(1)) <= float(m.group(2)) * PORT_SLACK + PORT_MS,
      'a published port\'s round trip: %s ms, a plain one %s ms' % (m and m.group(1), m and m.group(2)))
print('POD BENCH %s' % ('FAIL' if failed else 'PASS'))
sys.exit(1 if failed else 0)
