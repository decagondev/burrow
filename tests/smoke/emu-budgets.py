#!/usr/bin/env python3
"""emu-budgets.py - the emulators on Burrow against the host (W40-S10, make
emu-bench): Chocolate Doom's timedemo of demo1 (frames a second),
glxgears's last rate on llvmpipe and DOSBox Staging's spin.com at
cycles=max on its dynamic core (blocks in 36 ticks), each as a share of
the same build's on the host's Xvfb (the console's timedemo against the
host's in X: PIT-167). W40-S10 measured under KVM on four CPUs: the
timedemo 303 fps in X and 783 on the console against 1051, glxgears 190
against 670, spin 1.51 million blocks against 4.27; the budgets keep about
two thirds of those shares. SHARE holds the share Burrow keeps
under each accel, FLOOR the least it may be anywhere. Prints EMU BENCH
lines; exit 1 if a number is missing or under its budget.
Usage: emu-budgets.py <host.log> <smoke-emu-bench.log> [accel]
Docs: docs/04-plan/waves/WAVE-40-sdl-emulators.md (S10)."""
import re
import sys

# name: (pattern of its number, {accel: share of the host's}, floor)
MEASURES = {
    'doom timedemo fps': (r'(?<!console: )timed \d+ gametics in \d+ realtics \(([0-9.]+) fps\)', {'kvm': 0.2}, 10.0),
    # the console (burrowfb) against the host's X (PIT-167)
    'doom console fps': (r'timed \d+ gametics in \d+ realtics \(([0-9.]+) fps\)', {'kvm': 0.5}, 10.0),
    'glxgears fps': (r'frames in [0-9.]+ seconds = +([0-9.]+) FPS', {'kvm': 0.2}, 5.0),
    'dosbox spin blocks': (r'spin: (\d+) blocks in 36 ticks', {'kvm': 0.25}, 1000.0),
}


def last(text, pattern):
    m = re.findall(pattern, text)
    return float(m[-1]) if m else None


def main():
    host = open(sys.argv[1], errors='replace').read()
    burrow = open(sys.argv[2], errors='replace').read()
    accel = sys.argv[3] if len(sys.argv) > 3 else 'tcg'
    bad = 0
    for name, (pattern, share, floor) in MEASURES.items():
        h, b = last(host, pattern), last(burrow, pattern)
        if h is None or b is None:
            print('EMU BENCH FAIL %s: host %s, Burrow %s (missing)' % (name, h, b))
            bad += 1
            continue
        want = max(floor, h * share.get(accel, 0))
        ok = b >= want
        print('EMU BENCH %s %-20s host %10.1f  Burrow %10.1f  (%3.0f%%; wants %.1f, %s)'
              % ('ok  ' if ok else 'MISS', name, h, b, 100 * b / h, want, accel))
        bad += not ok
    sys.exit(1 if bad else 0)


main()
