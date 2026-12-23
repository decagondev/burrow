#!/usr/bin/env python3
"""rust-budgets.py - Rust build times on Burrow beside the host's (W54-S06,
make rust-bench): reads tests/rust/bench.sh's "bench: <name> <ms>" lines
from the host's run on four CPUs and from the smoke log of the Burrow boot,
prints a table, and checks each of Burrow's times against BUDGETS for the
accelerator: at most a multiple of the host's. TCG has none (its ratios are
not Burrow's).

Usage: rust-budgets.py <host.txt> <smoke.log> <accel>
Docs: docs/04-plan/waves/WAVE-54-rust.md (S06), BUG-0274, BUG-0276.
"""
import re
import sys

NAMES = ["rustc-5", "hello-cold", "hello-changed", "ripgrep-cold", "ripgrep-warm", "search"]
# accel -> {name: max ratio Burrow/host}: about twice what was measured on
# 2026-12-23 (i9-8950HK, four CPUs, two runs: 2.4, 4.7-5.0, 4.6-4.8, 3.4,
# 3.0-6.0, 15). The last two take the host 30 to 100 ms, read in steps of 10.
# ripgrep-cold is held closer: W55 brought it from 3.4 to 2.6-2.7 by asking the
# Go kernel less often, and losing that must fail (BUG-0276).
BUDGETS = {"kvm": {"rustc-5": 5, "hello-cold": 10, "hello-changed": 10,
                   "ripgrep-cold": 3.3, "ripgrep-warm": 12, "search": 30}}
# bash ends its bracketed paste (ESC [ ? 2004 l) in front of the first line
LINE = re.compile(r"^(?:\x1b\[[0-9;?]*[A-Za-z])*bench: (\S+) (\d+)\s*$")


def read(path):
    out = {}
    with open(path, "rb") as f:
        for raw in f:
            m = LINE.match(raw.decode("utf-8", "replace").replace("\r", "").rstrip("\n"))
            if m:
                out[m.group(1)] = int(m.group(2))
    return out


def main():
    host, burrow, accel = read(sys.argv[1]), read(sys.argv[2]), sys.argv[3]
    missing = [n for n in NAMES if n not in host or n not in burrow]
    if missing:
        sys.exit(f"RUST BENCH FAIL: no result for {', '.join(missing)}")
    ratio = {n: burrow[n] / max(host[n], 10) for n in NAMES}  # /proc/uptime counts in 10 ms
    print(f"{'step':<15}{'Burrow ms':>11}{'host ms':>10}{'ratio':>8}")
    for n in NAMES:
        print(f"{n:<15}{burrow[n]:>11}{host[n]:>10}{ratio[n]:>8.1f}")
    budget = BUDGETS.get(accel)
    if not budget:
        print(f"RUST BENCH PASS (printed; no budgets for ACCEL={accel})")
        return
    bad = [f"{n} {ratio[n]:.1f}x > {budget[n]}x" for n in NAMES if ratio[n] > budget[n]]
    if bad:
        sys.exit("RUST BENCH FAIL: " + "; ".join(bad))
    print(f"RUST BENCH PASS (within the {accel} budgets)")


if __name__ == "__main__":
    main()
