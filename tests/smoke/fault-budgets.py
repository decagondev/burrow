#!/usr/bin/env python3
"""fault-budgets.py - check make fault-bench's page faults (W36-S01,
BUG-0104) against their budgets, beside the host's.

Usage: fault-budgets.py <accel> <cpus> <smoke-fault-bench.log> <fault-bench-host.txt>

Reads user/faultbench's "fault: <name> <value> us" and "... MiB/s" lines
from Burrow's serial log and from the host's run of the same program, and
fails (exit 1) when one of Burrow's is over (or, for a speed, under) its
budget for the accelerator and the number of CPUs, or missing. The nucleus's steps of a first
touch ("fault: step ...") and the Go kernel's calls per fault ("fault:
trace go-call...") are printed, not budgeted; the number of faults the
traced first touches took is (TRACED_MIN..TRACED_MAX).

S01 set the budgets at about twice what it measured (2026-11-27; the host
is WSL's Linux on the same machine, 2.4-2.6 us a first write, 1.0 a read,
3.4-3.5 a copy-on-write break, 1300 MiB/s fresh): under KVM on four CPUs
14.5-16.7 us a first write, 16.4-17.1 a read, 15.3-15.6 a break, 241-242
MiB/s fresh (gate to taken 2.3-2.7 us, Go 8.3-9.3 with 3.6-3.8 futex calls
a fault, replied to resumed 4.0-4.1); on one CPU 33.1, 32.8, 34.5 and 116
(Go 27.5, no futex calls); under TCG 315, 316, 303 and 13 on four CPUs,
181, 192, 228 and 18 on one. Later slices of W36 only tighten them.

S02 answered first touches on the dispatcher and filled anonymous memory
16 pages a fault once the page below is backed: under KVM on four CPUs
2.25 us a first write, 2.26 a read, 1339 MiB/s fresh; on one CPU 1.82,
1.87 and 1643; under TCG 22.0, 21.6 and 107 on four, 18.9, 19.2 and 108
on one. The first touches' budgets are about twice that; copy-on-write
keeps S01's until S03.
Docs: docs/04-plan/waves/WAVE-36-bare-metal-speed.md.
"""
import re
import sys

# name: (kind, kvm on four CPUs, kvm on one, tcg). "us" is most
# microseconds a page, "MiB/s" least.
BUDGETS = {
    "first-write": ("us", 5, 5, 50),
    "first-read": ("us", 5, 5, 50),
    "cow-write": ("us", 35, 70, 700),
    "fresh-fill": ("MiB/s", 650, 800, 50),
    "reused-fill": ("MiB/s", 20000, 20000, 140),
}

# faultbench traces TRACED_TOUCHES first touches, 8 buffers of 256 pages
# written from the bottom up. Since W36-S02 anonymous fault-around fills 16
# pages a fault once the page below is backed: 1 + 16 faults a buffer, 136
# in all; one a page (2048) means fault-around is off.
TRACED_TOUCHES = 2048
TRACED_MIN, TRACED_MAX = 100, 300

LINE = r'^fault: %s ([0-9.]+) (us|MiB/s)'


def values(text):
    out = {}
    for name in BUDGETS:
        m = re.search(LINE % re.escape(name), text, re.M)
        if m:
            out[name] = float(m.group(1))
    return out


def main():
    accel, cpus, log_path, host_path = sys.argv[1], int(sys.argv[2]), sys.argv[3], sys.argv[4]
    col = 3 if accel != "kvm" else 2 if cpus == 1 else 1
    log = open(log_path, errors='replace').read()
    burrow, host = values(log), values(open(host_path, errors='replace').read())
    failed = False
    for name, budget in BUDGETS.items():
        kind, limit = budget[0], budget[col]
        value = burrow.get(name)
        ok = value is not None and (value <= limit if kind == "us" else value >= limit)
        failed |= not ok
        shown = 'missing' if value is None else '%.2f %s' % (value, kind)
        side = "most" if kind == "us" else "least"
        ratio = ''
        if value and name in host and host[name]:
            times = value / host[name] if kind == "us" else host[name] / value
            ratio = ', %.1fx the host\'s %.2f' % (times, host[name])
        print("FAULT BENCH %s %s %s (budget at %s %g %s%s)" % (
            'ok   ' if ok else 'MISS ', name, shown, side, limit, kind, ratio))
    m = re.search(r'^fault: trace nr \d+ on 1 count (\d+) skipped (\d+)', log, re.M)
    faults = int(m.group(1)) if m else 0
    ok = TRACED_MIN <= faults <= TRACED_MAX
    failed |= not ok
    print("FAULT BENCH %s traced faults: %d for %d first touches (budget %d to %d: fault-around, W36-S02)" % (
        'ok   ' if ok else 'MISS ', faults, TRACED_TOUCHES, TRACED_MIN, TRACED_MAX))
    for step, us in re.findall(r'^fault: step (\S+) ([0-9.]+) us', log, re.M):
        print("FAULT BENCH step  first touch %s %s us" % (step, us))
    for line in re.findall(r'^fault: trace (go-call.*)$', log, re.M):
        print("FAULT BENCH       %s" % line.strip())
    sys.exit(1 if failed else 0)


main()
