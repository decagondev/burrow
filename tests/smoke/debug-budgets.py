#!/usr/bin/env python3
"""debug-budgets.py - check make debug-bench's numbers (W35-S07) against
their budgets.

Usage: debug-budgets.py <host-lines> <smoke-debug-bench.log> <accel>

Reads tests/debugdemo/bench.sh's "db: <name> <value> <unit>" lines from the
host's run and from Burrow's serial log, prints both and their ratio, and
fails (exit 1) when one of Burrow's is missing or outside its budget for
the accelerator: plain, strace and traced are microseconds per getppid (at
most), steps is single steps per second (at least). A traced call costs two
round trips through the tracer, each a stop, a wait4 and a ptrace call, so
it is many times a plain call's on both machines. The budgets are about
twice what the wave measured (BUDGETS's comments): under KVM Burrow traces a
call faster than the host (WSL, itself in a VM) and steps 1.4 times as
fast; its plain call is 38 times the host's, the round trip RISKS R-09
names, not tracing.
Docs: docs/04-plan/waves/WAVE-35-debugging.md (S07).
"""
import re
import sys

BUDGETS = {  # name: (kvm, tcg); "steps" is a floor, the rest ceilings
    # measured 2026-11-27, four CPUs (KVM twice, TCG once; the host is WSL):
    "plain": (15, 450),          # 7.2-7.3 us, TCG 216 (the host 0.19: RISKS R-09)
    "strace": (370, 7000),       # 185-186 us, TCG 3453 (the host 139-145)
    "traced": (170, 2800),       # 78-83 us, TCG 1393 (the host 127-130)
    "steps": (9000, 550),        # 18770-18905 /s, TCG 1142 (the host 13700-13850)
}
LINE = re.compile(r"db: (plain|strace|traced|steps) ([0-9.]+) (us|/s)")


def values(path):
    return {m.group(1): float(m.group(2)) for m in map(LINE.search, open(path, errors="replace")) if m}


def main():
    host, burrow = values(sys.argv[1]), values(sys.argv[2])
    col = 0 if sys.argv[3] == "kvm" else 1
    failed = False
    for name, budget in BUDGETS.items():
        b, h, most = burrow.get(name), host.get(name), budget[col]
        floor = name == "steps"
        ok = b is not None and (b >= most if floor else b <= most)
        failed |= not ok
        unit = "/s" if floor else "us"
        ratio = "" if b is None or not h else " (%.1fx the host's %.2f %s)" % (b / h, h, unit)
        print("DEBUG BENCH %s %-6s %s %s%s (budget %s %g %s)" % (
            "ok   " if ok else "MISS ", name, "missing" if b is None else "%.2f" % b, unit, ratio,
            "at least" if floor else "at most", most, unit))
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
