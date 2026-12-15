#!/usr/bin/env python3
"""rdp-budgets.py - a remote desktop on Burrow (W49-S04, make rdp-bench):
rdptestd's bench numbers for the same xfreerdp on the host's Xvfb and in
dwm on Burrow. A frame is a 40-pixel strip of an 800x600 desktop,
uncompressed, and the rate counts frames the client acknowledged with two
in flight; a key is timed from its arrival at the server to the
acknowledgement of the frame that answers it, the median of ten.
W49-S04 measured, under KVM on four CPUs, 32 frames a second against
the host's 599 and a key in 3.5 ms against 0.4; KVM's budgets are half
that rate and under three times that time, TCG's loose floors (not yet
measured). Each frame is 96 KB, so 32 a second is about 3 MB/s, the
rate Burrow's TCP downloads from the host run at (make net-bench, RISKS
R-09): the host's rate is printed but not a budget. Prints RDP BENCH
lines.
Usage: rdp-budgets.py <host-rdptestd.log> <burrow-rdptestd.log> [accel]
Docs: docs/04-plan/waves/WAVE-49-rdp.md (S04)."""
import re
import sys

LEAST_RATE = {'kvm': 16.0, 'tcg': 2.0}
KEY_MS = {'kvm': 10.0, 'tcg': 500.0}


def numbers(path):
    text = open(path, errors='replace').read()
    rate = re.findall(r'bench: \d+ frames acknowledged in [0-9.]+ s: ([0-9.]+) a second', text)
    key = re.findall(r'bench: key latency median ([0-9.]+) ms', text)
    return (float(rate[-1]) if rate else None, float(key[-1]) if key else None)


(host_rate, host_key), (rate, key) = numbers(sys.argv[1]), numbers(sys.argv[2])
accel = sys.argv[3] if len(sys.argv) > 3 else 'tcg'
print('RDP BENCH      frames a second: host %s, Burrow %s (%s)' % (host_rate, rate, accel))
print('RDP BENCH      key to frame, median ms: host %s, Burrow %s' % (host_key, key))
if None in (host_rate, host_key, rate, key):
    sys.exit('RDP BENCH FAIL: a number is missing')
want_rate = LEAST_RATE.get(accel, LEAST_RATE['tcg'])
want_key = KEY_MS.get(accel, KEY_MS['tcg'])
ok_rate, ok_key = rate >= want_rate, key <= want_key
print('RDP BENCH %s frames: %.0f a second, wants %.0f or more' % ('ok   ' if ok_rate else 'MISS ', rate, want_rate))
print('RDP BENCH %s keys: %.1f ms, wants %.0f or less' % ('ok   ' if ok_key else 'MISS ', key, want_key))
sys.exit(0 if ok_rate and ok_key else 1)
