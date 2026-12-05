#!/usr/bin/env python3
"""go-budgets.py - Go build and test times on Burrow beside the host's
(W43-S07, make go-bench): reads tests/go/bench.sh's "bench: <name> <ms>"
lines from the host's run and from the smoke log of the Burrow boot, prints
a table, and checks each of Burrow's times against BUDGETS for the
accelerator: at most a multiple of the host's. Budgets come from
measurements (S07's DEVLOG entry); TCG has none (no KVM in CI, and TCG's
ratios are not Burrow's).

Usage: go-budgets.py <host.txt> <smoke.log> <accel>
Docs: docs/04-plan/waves/WAVE-43-go-toolchain.md (S07).
"""
import re
import sys

NAMES = ["hello-cold", "hello-warm", "kernel-cold", "kernel-warm", "test-vfs"]
# accel -> {name: max ratio Burrow/host}.
BUDGETS = {
    # Measured 2026-12-04 (S07) with Burrow on 4 CPUs and the host on 16:
    # 1.7, 0.7, 2.1, 1.1, 2.2; budgets about twice those.
    "kvm": {"hello-cold": 3.5, "hello-warm": 1.5, "kernel-cold": 4.0,
            "kernel-warm": 2.5, "test-vfs": 4.5},
}
LINE = re.compile(r"^bench: (\S+) (\d+)\s*$")


def read(path):
    out = {}
    with open(path, "rb") as f:
        for raw in f:
            m = LINE.match(raw.decode("utf-8", "replace").rstrip("\r\n"))
            if m:
                out[m.group(1)] = int(m.group(2))
    return out


def main():
    host, burrow, accel = read(sys.argv[1]), read(sys.argv[2]), sys.argv[3]
    missing = [n for n in NAMES if n not in host or n not in burrow]
    if missing:
        sys.exit(f"GO BENCH FAIL: no result for {', '.join(missing)}")
    print(f"{'step':<13}{'Burrow ms':>11}{'host ms':>10}{'ratio':>8}")
    for n in NAMES:
        print(f"{n:<13}{burrow[n]:>11}{host[n]:>10}{burrow[n] / max(host[n], 1):>8.1f}")
    budget = BUDGETS.get(accel)
    if not budget or any(v is None for v in budget.values()):
        print(f"GO BENCH PASS (printed; no budgets for ACCEL={accel})")
        return
    bad = [f"{n} {burrow[n] / max(host[n], 1):.1f}x > {budget[n]}x" for n in NAMES
           if burrow[n] / max(host[n], 1) > budget[n]]
    if bad:
        sys.exit("GO BENCH FAIL: " + "; ".join(bad))
    print(f"GO BENCH PASS (within the {accel} budgets)")


if __name__ == "__main__":
    main()
