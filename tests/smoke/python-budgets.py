#!/usr/bin/env python3
"""python-budgets.py - check make python-bench's numbers (W29-S06): the
same tests/py/bench.py with the same static python3 on Burrow and on the
host.

Usage: python-budgets.py <smoke-python-bench.log> <host's output>

Reads the "pybench: <name> <value> <unit>" lines of both runs and prints
each beside the host's with the ratio (how many times slower Burrow is);
fails (exit 1) when a line is missing, a ratio is over its budget for the
accelerator in ACCEL (tcg, the default, or kvm), or the pool's speed-up on
four CPUs is under MIN_SPEEDUP. Start-up and the loop are times (Burrow's
over the host's), json and re are rates (the host's over Burrow's).
BUDGETS: what W29-S06 measured (2026-11-21, the disks on virtio-blk),
with room. KVM, two runs: start-up 0.70-0.77 s against the host's 0.08
(9.3-9.6x: python3 and its imports are read from FAT every time, as Burrow
keeps no file data between reads, PIT-112), the loop 1.06-1.08x, json
1.48-1.50x, re 1.32-1.33x, the pool 3.39-3.89x on four CPUs (the host
2.78-3.13x). TCG, one run: start-up 35x, the loop 15x, json 26x, re 35x,
the pool 3.63x; TCG varies by half from run to run (PIT-89). With the disks
on IDE, start-up doubles and the pool's speed-up falls to 2 (BUG-0066).
Docs: docs/04-plan/waves/WAVE-29-python.md.
"""
import os
import re
import sys

BUDGETS = {  # most times slower than the host, by accelerator (W29-S06)
    # W33-S05 (the page cache, 2026-11-25): start-up 105 ms, 1.13x the host's.
    # W36-S03 (2026-11-27): a pool's start 1.80x the host's with forkserver, 4.19x with
    # fork (fork and exit each about 3x, BUG-0105); tcg's pool budgets are not measured yet.
    # W36-S05 (2026-11-27): start-up 0.43x (a slow host run; 1.13x in W33), the pool 1.75x and 4.45x; start-up and the
    # forkserver pool tightened.
    "kvm": {"startup": 2.0, "loop": 1.3, "json": 1.8, "re": 1.6, "poolstart": 2.5, "poolstartfork": 6.0},
    "tcg": {"startup": 60.0, "loop": 25.0, "json": 40.0, "re": 50.0, "poolstart": 100.0, "poolstartfork": 100.0},
}
TIMES = ("startup", "loop", "poolstart", "poolstartfork")
RATES = ("json", "re")
MIN_SPEEDUP = 2.5  # on four CPUs, as smp-bench asks of C and Go
LINE = re.compile(r"pybench: (\w+) ([\d.]+) (ms|MB/s|x on (\d+) CPUs)")


def read(path):
    found = {}
    for m in LINE.finditer(open(path, errors="replace").read()):
        found[m.group(1)] = (float(m.group(2)), m.group(4))
    return found


def main():
    burrow, host = read(sys.argv[1]), read(sys.argv[2])
    accel = os.environ.get("ACCEL", "tcg")
    budgets = BUDGETS.get(accel, BUDGETS["tcg"])
    failed = False
    for name in TIMES + RATES:
        if name not in burrow or name not in host:
            print("PYTHON BENCH MISS %s: no result from %s" % (name, "Burrow" if name not in burrow else "the host"))
            failed = True
            continue
        b, h = burrow[name][0], host[name][0]
        ratio = b / max(h, 1e-9) if name in TIMES else h / max(b, 1e-9)
        ok = ratio <= budgets[name]
        failed |= not ok
        unit = "ms" if name in TIMES else "MB/s"
        print("PYTHON BENCH %s %s: Burrow %.1f %s, host %.1f %s: %.2fx (budget %.1fx, %s)"
              % ("ok  " if ok else "SLOW", name, b, unit, h, unit, ratio, budgets[name], accel))
    if "speedup" not in burrow:
        print("PYTHON BENCH MISS speedup: no result from Burrow")
        return 1
    speedup, cpus = burrow["speedup"][0], int(burrow["speedup"][1] or 0)
    host_speedup = host.get("speedup", (0.0, None))[0]
    ok = cpus < 4 or speedup >= MIN_SPEEDUP
    failed |= not ok
    print("PYTHON BENCH %s speedup: %.2fx on %d CPUs (host %.2fx; budget %.1fx on four)"
          % ("ok  " if ok else "SLOW", speedup, cpus, host_speedup, MIN_SPEEDUP))
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
