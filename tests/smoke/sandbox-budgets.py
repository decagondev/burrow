#!/usr/bin/env python3
"""sandbox-budgets.py - what sandboxing costs (W38-S07, make sandbox-bench):
reads user/lat's four runs from one boot's serial log (plain with ASLR,
under Docker's default profile by scload, in a Landlock domain by Linux's
sandboxer, and without ASLR by setarch -R) and holds them to M38's
budgets. The runs share a boot, so the noise between boots (PIT-89) does
not count. Docker's profile runs its 1170-odd instructions on calls the allow
cache cannot answer, and getpid is in the cache: M38 wants it under 2 us
more than the plain run under KVM. A Landlock domain is asked only on a
path, so getpid and the ping-pongs pay nothing, and the layout does not
change a call's cost: getpid within 20% (plus 0.5 us) of the plain run
(Landlock) and of the fixed layout (ASLR), getpid itself moving 16%; the ping-pongs
of four runs that should be alike differ by up to 30% in one boot under
KVM (futex 15.2 to 19.8 us, W38-S07), so they get 40%. Budgets per ACCEL.
Usage: sandbox-budgets.py <smoke-sandbox-bench.log> [accel]
Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S07)."""
import re
import sys

RUNS = ['plain (ASLR)', 'Docker profile', 'Landlock', 'no ASLR']
NAMES = ('getpid', 'clock', 'pipe', 'futex', 'socketpair', 'tcp')
SECCOMP_MORE_US = {'kvm': 2.0, 'tcg': 30.0}  # M38: Docker's profile on getpid (TCG's getpid moves 10%, 20 us)
SLACK, SLACK_US = 1.20, 0.5                  # getpid: Landlock and ASLR against plain (16% noise)
PING_SLACK = 1.40                            # the ping-pongs' noise between runs (30%)

log = open(sys.argv[1], errors='replace').read()
accel = sys.argv[2] if len(sys.argv) > 2 else 'tcg'
runs = log.split('lat: ok')[:-1]
if len(runs) != len(RUNS):
    sys.exit('SANDBOX BENCH FAIL: %d runs of lat in the log, want %d' % (len(runs), len(RUNS)))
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
    print('SANDBOX BENCH %s %s' % ('ok   ' if ok else 'MISS ', what))


for run, v in zip(RUNS, vals):
    print('SANDBOX BENCH      %-15s ' % run + ' '.join('%s %s' % (k, '-' if x is None else '%.2f' % x) for k, x in v.items()))
plain, docker, ll, fixed = vals
g0, most = plain['getpid'], SECCOMP_MORE_US.get(accel, SECCOMP_MORE_US['tcg'])
check(None not in (g0, docker['getpid']) and docker['getpid'] - g0 < most,
      'Docker\'s profile: getpid %s us, plain %s (under %g us more, %s)' % (docker['getpid'], g0, most, accel))
for name in ('getpid', 'pipe', 'futex'):
    slack, extra = (SLACK, SLACK_US) if name == 'getpid' else (PING_SLACK, 0)
    a, b = ll[name], plain[name]
    check(None not in (a, b) and a <= b * slack + extra, 'Landlock: %s %s us, plain %s' % (name, a, b))
    a, b = plain[name], fixed[name]
    check(None not in (a, b) and a <= b * slack + extra, 'ASLR: %s %s us, fixed layout %s' % (name, a, b))
sys.exit(1 if failed else 0)
