#!/usr/bin/env python3
"""gcc-budgets.py - compile times on Burrow beside the host's (W30-S06,
make gcc-bench): reads tests/gcc/bench.sh's "bench: <name> <ms>" lines from
the host's run and from the smoke log of the Burrow boot, prints a table,
and checks Burrow against BUDGETS for the accelerator: each compile at most
a multiple of the host's time, and Lua's make -j on every CPU at least a
speed-up over -j1 on Burrow itself. Budgets come from measurements (S06's
DEVLOG entry); TCG has none (no KVM in CI, and TCG's ratios are not
Burrow's).

Usage: gcc-budgets.py <host.txt> <smoke.log> <accel>
Docs: docs/04-plan/waves/WAVE-30-gcc.md (S06).
"""
import re
import sys

# accel -> {name: max ratio Burrow/host}, plus "speedup": min lua-j1/lua-jN.
BUDGETS = {
    # Measured 2026-11-22 under KVM, four CPUs, beside a 16-thread host:
    # 6.8x, 4.6x, 4.9x, 8.8x and a 2.51x speed-up; about 1.5 times that.
    # W33-S05 (the page cache, in-place ext2 writes, 2026-11-25): c-hello 2.0,
    # cxx-static 3.3, lua-j1 2.8, lua-jN 4.7 times the host's; about twice that.
    # W47-S04 (ext2's metadata written back, 2026-12-11): 1.8, 2.2, 1.8 and
    # 3.9 times the host's, a 2.26x speed-up; about twice that.
    "kvm": {"c-hello": 3.5, "cxx-static": 4.5, "lua-j1": 3.5, "lua-jN": 8, "speedup": 2.0},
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
    names = ["c-hello", "cxx-static", "lua-j1", "lua-jN"]
    missing = [n for n in names if n not in host or n not in burrow]
    if missing:
        sys.exit(f"GCC BENCH FAIL: no result for {', '.join(missing)}")
    print(f"{'compile':<12}{'Burrow ms':>11}{'host ms':>10}{'ratio':>8}")
    for n in names:
        print(f"{n:<12}{burrow[n]:>11}{host[n]:>10}{burrow[n] / max(host[n], 1):>8.1f}")
    speedup = burrow["lua-j1"] / max(burrow["lua-jN"], 1)
    print(f"Lua -j{burrow.get('cpus', '?')} speed-up on Burrow {speedup:.2f}x "
          f"(host -j{host.get('cpus', '?')}: {host['lua-j1'] / max(host['lua-jN'], 1):.2f}x)")
    budget = BUDGETS.get(accel)
    if not budget or any(v is None for v in budget.values()):
        print(f"GCC BENCH PASS (printed; no budgets for ACCEL={accel})")
        return
    bad = [f"{n} {burrow[n] / max(host[n], 1):.1f}x > {budget[n]}x" for n in names
           if burrow[n] / max(host[n], 1) > budget[n]]
    if speedup < budget["speedup"]:
        bad.append(f"speed-up {speedup:.2f}x < {budget['speedup']}x")
    if bad:
        sys.exit("GCC BENCH FAIL: " + "; ".join(bad))
    print(f"GCC BENCH PASS (within the {accel} budgets)")


if __name__ == "__main__":
    main()
