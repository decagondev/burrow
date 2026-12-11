#!/usr/bin/env python3
"""cache-budgets.py - make cache-bench's cold and warm runs (W33-S01).

Usage: cache-budgets.py <serial log of make cache-bench>

Reads the pairs tests/smoke/keys/cache-bench.keys prints ("cache: <what>
<cold|warm>" followed by gtkbench's first frame, or busybox time's
"real 0m S.SSs"), prints each with the warm run's speed-up, and fails
(exit 1) when a warm run is over its budget or a speed-up under its floor.
Budgets are per ACCEL (exported by the Makefile), from the measurements
when they were set (see BUDGETS). Docs: docs/04-plan/waves/WAVE-33-file-cache.md.
"""
import os
import re
import sys

# what: {accel: (most allowed warm ms, least warm speed-up)}, what it is.
# Measured when set (four CPUs, 2026-11-25), cold and warm: under KVM
# gtkbench 3159 and 366 ms, node -e 0 4800 and 210, the read 3890 and 330
# (busybox cat's small reads: a system call each); under TCG 10634 and 9055,
# 15850 and 6900, 10510 and 5270 (there a start is mostly emulated CPU
# time, relocating libraries, so the cache saves less). W47-S04 (2026-12-11)
# under KVM: warm 215, 90 and 180 ms; the KVM budgets about twice those.
BUDGETS = {
    'gtk': ({'kvm': (500, 3.0), 'tcg': (13000, 1.05)}, "gtkbench's first frame"),
    'node': ({'kvm': (250, 3.0), 'tcg': (10000, 1.5)}, 'node -e 0'),
    'read': ({'kvm': (400, 3.0), 'tcg': (8000, 1.5)}, "a read of ICU's 33 MB data file"),
}


def runs(text):
    """{(what, cold|warm|once): ms} from the log (once: cache-demo-check.py's
    one-off runs; xfocus's up-ms lines time gedit there, W33-S05)."""
    out, at = {}, None
    for line in text.splitlines():
        m = re.search(r'cache: (\w+) (cold|warm|once)$', line.strip())
        if m:
            at = (m.group(1), m.group(2))
            continue
        if at is None:
            continue
        m = re.search(r'(?:gtkbench: first-frame-ms|xfocus: \w+ up-ms) ([0-9.]+)', line)
        if m:
            out[at], at = float(m.group(1)), None
            continue
        m = re.search(r'real\s+(\d+)m\s*([0-9.]+)s', line)
        if m:
            out[at], at = (int(m.group(1)) * 60 + float(m.group(2))) * 1000, None
    return out


def main():
    seen = runs(open(sys.argv[1], errors='replace').read())
    accel = os.environ.get('ACCEL', 'tcg')
    failed = False
    for what, (per, desc) in BUDGETS.items():
        cold, warm = seen.get((what, 'cold')), seen.get((what, 'warm'))
        limit, floor = per.get(accel, per['tcg'])
        if cold is None or warm is None:
            print(f'CACHE BENCH MISSING {what} ({desc})')
            failed = True
            continue
        up = cold / warm if warm else float('inf')
        ok = warm <= limit and up >= floor
        failed |= not ok
        print(f"CACHE BENCH {'ok  ' if ok else 'OVER'} {what} cold {cold:g} ms, warm {warm:g} ms, "
              f"{up:.1f}x (warm budget {limit:g} ms on {accel}, at least {floor:g}x: {desc})")
    sys.exit(1 if failed else 0)


if __name__ == '__main__':
    main()
