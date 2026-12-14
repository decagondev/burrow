#!/usr/bin/env python3
"""dotnet-budgets.py - check make dotnet-bench's numbers (W48-S10): the same
tests/dotnet/bench build (Bench.dll) on the same .NET 10 runtime on Burrow
and on the host.

Usage: dotnet-budgets.py <smoke-dotnet-bench.log> <host's output>

Reads the "dnbench: <name> <value> ms" lines of both runs and prints each
beside the host's with the ratio (how many times slower Burrow is); fails
(exit 1) when a line is missing, a ratio is over its budget for the
accelerator in ACCEL (tcg, the default, or kvm), or the parallel loop's
speed-up on four CPUs is under MIN_SPEEDUP. A collector's mean pause is
floored at 1 ms on both sides. BUDGETS: first set from W48-S10's runs, with
room (the measured ratios are in the wave file and DEVLOG); TCG's are wide
(TCG varies by half from run to run, PIT-89).
Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S10).
"""
import os
import re
import sys

BUDGETS = {  # most times slower than the host, by accelerator (W48-S10)
    "kvm": {"startup": 8.0, "loop": 1.5, "gc": 6.0, "http": 4.0},  # quiet host: 3.8, 0.97, 3.2-3.4, 2.7
    "tcg": {"startup": 150.0, "loop": 40.0, "gc": 60.0, "http": 100.0},
}
NAMES = ("startup", "loop", "gc-workstation", "gc-server", "http")
MIN_SPEEDUP = 2.5  # on four CPUs, as smp-bench asks of C and Go
GC_FLOOR_MS = 1.0
LINE = re.compile(r"dnbench: ([\w-]+) ([\d.]+) (ms|x on (\d+) CPUs)")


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
            print("DOTNET BENCH MISS %s: no result from %s" % (name, "Burrow" if name not in burrow else "the host"))
            failed = True
            continue
        b, h = burrow[name][0], host[name][0]
        kind = "gc" if name.startswith("gc-") else name
        if kind == "gc":
            b, h = max(b, GC_FLOOR_MS), max(h, GC_FLOOR_MS)
        ratio = b / max(h, 1e-9)
        ok = ratio <= budgets[kind]
        failed |= not ok
        print("DOTNET BENCH %s %s: Burrow %.3f ms, host %.3f ms: %.2fx (budget %.1fx, %s)"
              % ("ok  " if ok else "SLOW", name, b, h, ratio, budgets[kind], accel))
    if "speedup" not in burrow:
        print("DOTNET BENCH MISS speedup: no result from Burrow")
        return 1
    speedup, cpus = burrow["speedup"][0], int(burrow["speedup"][1] or 0)
    host_speedup = host.get("speedup", (0.0, None))[0]
    ok = cpus < 4 or speedup >= MIN_SPEEDUP
    failed |= not ok
    print("DOTNET BENCH %s speedup: %.2fx on %d CPUs (host %.2fx; budget %.1fx on four)"
          % ("ok  " if ok else "SLOW", speedup, cpus, host_speedup, MIN_SPEEDUP))
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
