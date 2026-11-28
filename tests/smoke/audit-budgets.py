#!/usr/bin/env python3
"""audit-budgets.py - what audit costs (W37-S07, make audit-bench): reads
user/lat's four runs from one boot's serial log (no rule, audit off with
-e 0, a rule recording every getpid, the STIG's rules) and holds them to
M37's budgets. The runs share a boot, so TCG's noise between boots
(PIT-89) does not count: with no rule or audit off, getpid and the
ping-pongs are a plain boot's (lat-budgets.py's budgets) and audit off is
within 10% of no rule (one atomic load either way); with the STIG's rules
getpid is under twice the no-rule run (getpid is in none of them, so it
pays the bit of the union, not a record). The recorded run is printed,
not budgeted: every getpid there is a record in the ring.
Usage: audit-budgets.py <smoke-audit-bench.log>
Docs: docs/04-plan/waves/WAVE-37-audit.md."""
import re
import sys

RUNS = ['no rule', 'audit off', 'getpid recorded', 'STIG rules']
PLAIN_US = {'getpid': 130, 'pipe': 600, 'futex': 280}  # lat-budgets.py's
OFF_SLACK = 1.10   # audit off against no rule, the same boot
STIG_MOST = 2.0    # M37: the STIG's rules under twice a plain getpid

log = open(sys.argv[1], errors='replace').read()
runs = log.split('lat: ok')[:-1]
if len(runs) != len(RUNS):
    sys.exit('AUDIT BENCH FAIL: %d runs of lat in the log, want %d' % (len(runs), len(RUNS)))
vals = []
for text in runs:
    v = {}
    for name in ('getpid', 'clock', 'pipe', 'futex', 'socketpair', 'tcp'):
        m = list(re.finditer(r'^lat: %s ([0-9.]+) us' % name, text, re.M))
        v[name] = float(m[-1].group(1)) if m else None
    vals.append(v)
failed = False


def check(ok, what):
    global failed
    failed |= not ok
    print('AUDIT BENCH %s %s' % ('ok   ' if ok else 'MISS ', what))


for run, v in zip(RUNS, vals):
    print('AUDIT BENCH      %-16s ' % run + ' '.join('%s %s' % (k, '-' if x is None else '%.2f' % x) for k, x in v.items()))
none, off, rec, stig = vals
for i in (0, 1):
    for name, most in PLAIN_US.items():
        x = vals[i][name]
        check(x is not None and x <= most, '%s: %s %s us (budget %g)' % (RUNS[i], name, x, most))
g0 = none['getpid']
check(off['getpid'] is not None and off['getpid'] <= g0 * OFF_SLACK,
      'audit off: getpid %s us, no rule %s (at most %.0f%% more)' % (off['getpid'], g0, (OFF_SLACK - 1) * 100))
check(stig['getpid'] is not None and stig['getpid'] < g0 * STIG_MOST,
      'STIG rules: getpid %s us, under %.1fx no rule\'s %s' % (stig['getpid'], STIG_MOST, g0))
print('AUDIT BENCH      a recorded getpid costs %.2f us more than a plain one' % (rec['getpid'] - g0))
sys.exit(1 if failed else 0)
