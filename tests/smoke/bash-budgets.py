#!/usr/bin/env python3
"""bash-budgets.py - bash and GNU's tools on Burrow beside the host's
(W46-S06, make bash-bench): reads tests/bashdemo/bench.sh's
"bench: <name> <ms>" lines from the host's run and from the smoke log of
the Burrow boot, prints a table, and checks each of Burrow's times against
BUDGETS for the accelerator, as a multiple of the host's. Budgets come from
measurements (S06's DEVLOG entry); TCG has none (no KVM in CI, and TCG's
ratios are not Burrow's).

Usage: bash-budgets.py <host.txt> <smoke.log> <accel>
Docs: docs/04-plan/waves/WAVE-46-bash-gnu.md (S06).
"""
import re
import sys

NAMES = ["bash-start", "fork-wait", "gnu-pipeline", "tar-xzf"]
# accel -> {name: max ratio Burrow/host}.
BUDGETS = {
    # Measured 2026-12-10 under KVM, four CPUs, beside a 16-thread host:
    # 0.88x, 2.52x, 2.53x and 18.3x (tar xzf writes about 1,400 small files
    # to ext2, RISKS R-11); about 1.6 times that. W47-S04 (2026-12-11, ext2's
    # metadata written back at the sync, BUG-0196, BUG-0197): 0.97x, 2.21x,
    # 1.85x and 4.88x (tar xzf 2.6 s, 9.3 s before); tar-xzf about twice that.
    # W57-S07 (2026-12-29) on a bare-metal host, whose own bash starts in
    # 0.6 ms (the ratios above are to a WSL host): 4.07x, 4.87x, 1.99x and
    # 4.97x. W47's kernel on the same machine was no faster (354 ms against
    # 244, 977 against 987, 3125 against 3203, 1296 against 891).
    "kvm": {"bash-start": 6, "fork-wait": 7, "gnu-pipeline": 4, "tar-xzf": 10},
}
LINE = re.compile(r"bench: (\S+) (\d+)\s*$")  # bash may put ESC [ ? 2004 l first


def read(path):
    out = {}
    with open(path, "rb") as f:
        for raw in f:
            m = LINE.search(raw.decode("utf-8", "replace").rstrip("\r\n"))
            if m:
                out[m.group(1)] = int(m.group(2))
    return out


def main():
    host, burrow, accel = read(sys.argv[1]), read(sys.argv[2]), sys.argv[3]
    missing = [n for n in NAMES if n not in host or n not in burrow]
    if missing:
        sys.exit(f"BASH BENCH FAIL: no result for {', '.join(missing)}")
    print(f"{'bench':<14}{'Burrow ms':>11}{'host ms':>10}{'ratio':>8}")
    for n in NAMES:
        print(f"{n:<14}{burrow[n]:>11}{host[n]:>10}{burrow[n] / max(host[n], 1):>8.2f}")
    print(f"CPUs: Burrow {burrow.get('cpus', '?')}, host {host.get('cpus', '?')}")
    budget = BUDGETS.get(accel)
    if not budget or any(v is None for v in budget.values()):
        print(f"BASH BENCH PASS (printed; no budgets for ACCEL={accel})")
        return
    bad = [f"{n} {burrow[n] / max(host[n], 1):.2f}x > {budget[n]}x" for n in NAMES
           if burrow[n] / max(host[n], 1) > budget[n]]
    if bad:
        sys.exit("BASH BENCH FAIL: " + "; ".join(bad))
    print(f"BASH BENCH PASS (within the {accel} budgets)")


if __name__ == "__main__":
    main()
