#!/usr/bin/env python3
"""node-budgets.py - check make node-bench's numbers (W31-S06): the same
tests/node/bench.js with the same node on Burrow and on the host.

Usage: node-budgets.py <smoke-node-bench.log> <host's output>

Reads the "nodebench: <name> <value> <unit>" lines of both runs and prints
each beside the host's with the ratio (how many times slower Burrow is);
fails (exit 1) when a line is missing, a ratio is over its budget for the
accelerator in ACCEL (tcg, the default, or kvm), or the pool's speed-up on
four CPUs is under MIN_SPEEDUP. Start-up, the loop and an HTTP round trip
are times (Burrow's over the host's), json is a rate (the host's over
Burrow's). BUDGETS: what W31-S06 measured (2026-11-24, the disks on
virtio-blk), with room. KVM: start-up 0.86 s against the host's 0.035
(24x: node's pages are read from the ext2 disk at every start, as Burrow
keeps no file data between reads, PIT-112; the same node copied to /tmp
starts in 0.17 s), the loop 1.43x, json 1.70x, an HTTP round trip over
loopback 0.54 ms against 0.17 (3.2x: client and server in one process,
each of their socket and epoll calls a round trip through the dispatcher,
R-09), the pool 2.98-3.22x on four CPUs (the host 2.08-4.02x). Two runs. TCG
budgets are wide: TCG varies by half from run to run (PIT-89).
Docs: docs/04-plan/waves/WAVE-31-node.md (S06).
"""
import os
import re
import sys

BUDGETS = {  # most times slower than the host, by accelerator (W31-S06)
    # W33-S05 (the page cache, 2026-11-25): start-up 189 ms, 4.9x the host's.
    # W36-S05 (2026-11-27): start-up 3.38x, json 1.36x, http 3.57x; start-up and json tightened.
    "kvm": {"startup": 6.0, "loop": 2.0, "json": 2.0, "http": 6.0},
    "tcg": {"startup": 150.0, "loop": 40.0, "json": 50.0, "http": 100.0},
}
TIMES = ("startup", "loop", "http")
RATES = ("json",)
MIN_SPEEDUP = 2.5  # on four CPUs, as smp-bench asks of C and Go
LINE = re.compile(r"nodebench: (\w+) ([\d.]+) (ms|MB/s|x on (\d+) CPUs)")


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
            print("NODE BENCH MISS %s: no result from %s" % (name, "Burrow" if name not in burrow else "the host"))
            failed = True
            continue
        b, h = burrow[name][0], host[name][0]
        ratio = b / max(h, 1e-9) if name in TIMES else h / max(b, 1e-9)
        ok = ratio <= budgets[name]
        failed |= not ok
        unit = "ms" if name in TIMES else "MB/s"
        print("NODE BENCH %s %s: Burrow %.3f %s, host %.3f %s: %.2fx (budget %.1fx, %s)"
              % ("ok  " if ok else "SLOW", name, b, unit, h, unit, ratio, budgets[name], accel))
    if "speedup" not in burrow:
        print("NODE BENCH MISS speedup: no result from Burrow")
        return 1
    speedup, cpus = burrow["speedup"][0], int(burrow["speedup"][1] or 0)
    host_speedup = host.get("speedup", (0.0, None))[0]
    ok = cpus < 4 or speedup >= MIN_SPEEDUP
    failed |= not ok
    print("NODE BENCH %s speedup: %.2fx on %d CPUs (host %.2fx; budget %.1fx on four)"
          % ("ok  " if ok else "SLOW", speedup, cpus, host_speedup, MIN_SPEEDUP))
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
