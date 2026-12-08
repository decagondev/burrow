#!/usr/bin/env python3
"""java-budgets.py - check make java-bench's numbers (W45-S09): the same
tests/java/bench/Bench.java with the same JDK on Burrow and on the host.

Usage: java-budgets.py <smoke-java-bench.log> <host's output>

Reads the "javabench: <name> <value> <unit>" lines of both runs and prints
each beside the host's with the ratio (how many times slower Burrow is);
fails (exit 1) when a line is missing, a ratio is over its budget for the
accelerator in ACCEL (tcg, the default, or kvm), or the pool's speed-up on
four CPUs is under MIN_SPEEDUP. Every line but the speed-up is a time.
A collector's mean pause is floored at 1 ms on both sides: ZGC's and
Shenandoah's pauses are below the millisecond the MXBeans count in.
BUDGETS: what W45-S09 measured (2026-12-08), with room. KVM, four CPUs:
start-up (java -version, the best of five) 147 ms against the host's 38
(3.9x), the JIT loop 1.09x, mean pauses Serial 0.84x, Parallel 1.45x, G1 1.68x (ZGC and
Shenandoah under a millisecond on both), an HTTP round trip over loopback
1.02 ms against 0.73 (1.4x), the pool 3.12x on four CPUs (the host 3.29x).
TCG's are wide (TCG varies by half from run to run, PIT-89).
Docs: docs/04-plan/waves/WAVE-45-java.md (S09).
"""
import os
import re
import sys

BUDGETS = {  # most times slower than the host, by accelerator (W45-S09)
    "kvm": {"startup": 6.0, "loop": 1.5, "gc": 3.0, "http": 3.0},
    "tcg": {"startup": 150.0, "loop": 40.0, "gc": 60.0, "http": 100.0},
}
NAMES = ("startup", "loop", "gc-serial", "gc-parallel", "gc-g1", "gc-zgc", "gc-shenandoah", "http")
MIN_SPEEDUP = 2.5  # on four CPUs, as smp-bench asks of C and Go
GC_FLOOR_MS = 1.0
LINE = re.compile(r"javabench: ([\w-]+) ([\d.]+) (ms|x on (\d+) CPUs)")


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
    for name in NAMES:
        if name not in burrow or name not in host:
            print("JAVA BENCH MISS %s: no result from %s" % (name, "Burrow" if name not in burrow else "the host"))
            failed = True
            continue
        b, h = burrow[name][0], host[name][0]
        kind = "gc" if name.startswith("gc-") else name
        if kind == "gc":
            b, h = max(b, GC_FLOOR_MS), max(h, GC_FLOOR_MS)
        ratio = b / max(h, 1e-9)
        ok = ratio <= budgets[kind]
        failed |= not ok
        print("JAVA BENCH %s %s: Burrow %.3f ms, host %.3f ms: %.2fx (budget %.1fx, %s)"
              % ("ok  " if ok else "SLOW", name, b, h, ratio, budgets[kind], accel))
    if "speedup" not in burrow:
        print("JAVA BENCH MISS speedup: no result from Burrow")
        return 1
    speedup, cpus = burrow["speedup"][0], int(burrow["speedup"][1] or 0)
    host_speedup = host.get("speedup", (0.0, None))[0]
    ok = cpus < 4 or speedup >= MIN_SPEEDUP
    failed |= not ok
    print("JAVA BENCH %s speedup: %.2fx on %d CPUs (host %.2fx; budget %.1fx on four)"
          % ("ok  " if ok else "SLOW", speedup, cpus, host_speedup, MIN_SPEEDUP))
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
