#!/usr/bin/env python3
"""gtk-budgets.py - make gtk-bench's numbers (W32-S06) against GTK's budgets.

Usage: gtk-budgets.py <serial log of the Burrow boot> <output of gtk-bench-host.sh>

Reads "gtkbench: first-frame-ms N", "gtkbench: redraw-ms N" (three runs of
gtkbench each) and "xfocus: gedit up-ms N" (two starts of gedit) from both,
prints Burrow's beside the host's with the ratio, and fails (exit 1) when
one of Burrow's is over its budget or missing. The cold start is the first
run; the warm one the best of the others. Budgets are per ACCEL (exported
by the Makefile) and sit above what Burrow measured when they were set
(see BUDGETS). Docs: docs/04-plan/waves/WAVE-32-gtk.md (S06).
"""
import os
import re
import sys

# name: {accel: most allowed}, what it measures. Measured when set (four
# CPUs, 2026-11-25): KVM cold 2470 ms, warm 2060 ms, redraw 20-22 ms, gedit
# 4191 ms; TCG (beside another boot) 8809 ms, 11205 ms, 290 ms, 19271 ms;
# the host 260 ms, 6.4 ms, 530 ms.
BUDGETS = {
    'first-frame-cold-ms': ({'kvm': 3500, 'tcg': 15000}, "gtkbench's first run: exec to its first frame"),
    # W33-S05 (the page cache, 2026-11-25, KVM): warm 374 ms, gedit 817 ms,
    # 1.2x the host's each; cold 3429 ms (the disk), its budget kept.
    'first-frame-warm-ms': ({'kvm': 1000, 'tcg': 15000}, 'the best of the next two runs'),
    'redraw-ms': ({'kvm': 35, 'tcg': 450}, "the window's whole draw, the worst of the three runs' averages"),
    'gedit-up-ms': ({'kvm': 2500, 'tcg': 30000}, "gedit's start to its window, the best of two"),
}


def numbers(path):
    text = open(path, errors='replace').read()
    first = [float(v) for v in re.findall(r'gtkbench: first-frame-ms ([0-9.]+)', text)]
    redraw = [float(v) for v in re.findall(r'gtkbench: redraw-ms ([0-9.]+)', text)]
    gedit = [float(v) for v in re.findall(r'xfocus: gedit up-ms ([0-9.]+)', text)]
    seen = {}
    if first:
        seen['first-frame-cold-ms'] = first[0]
    if len(first) > 1:
        seen['first-frame-warm-ms'] = min(first[1:])
    if redraw:
        seen['redraw-ms'] = max(redraw)
    if gedit:
        seen['gedit-up-ms'] = min(gedit)
    return seen


def main():
    burrow, host = numbers(sys.argv[1]), numbers(sys.argv[2])
    accel = os.environ.get('ACCEL', 'tcg')
    failed = False
    for name, (most, what) in BUDGETS.items():
        value, limit, base = burrow.get(name), most.get(accel, most['tcg']), host.get(name)
        ok = value is not None and value <= limit
        failed |= not ok
        shown = 'missing' if value is None else f'{value:g}'
        ratio = f', {value / base:.1f}x the host\'s {base:g}' if value is not None and base else ''
        print(f"GTK BENCH {'ok  ' if ok else 'OVER'} {name} {shown}{ratio} (budget {limit:g} on {accel}: {what})")
    sys.exit(1 if failed else 0)


if __name__ == '__main__':
    main()
