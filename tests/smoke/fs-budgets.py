#!/usr/bin/env python3
"""fs-budgets.py <host-log> <burrow-log> <accel> [ext4-log] - make fs-bench's verdict
(W47-S01): tests/fsbench/fsbench.sh's "fsb:" lines from the host (labels
host-ext4, host-tmpfs) and from Burrow (ext2, the home on virtio-blk; tmp,
memfs). The disk writes each ext2 step makes (from /sys/block) are exact
whatever the host's load, so each step has a budget of writes; the time
of the judged steps together is held to a multiple of the same steps in
Burrow's /tmp, which pays the system calls and no disk (a loose budget per
accelerator: the host is shared and busy). W57-S07: a second Burrow log, of
the same boot on an ext4 root, is judged the same way and set beside the
first (its lines say ext2 too: the label the keys file types). Prints a table. Never writes a
file. Docs: docs/04-plan/waves/WAVE-47-ext2-speed.md.
"""
import re
import sys

# Measured 2026-12-10 under KVM before W47-S02: create 1504 writes (three
# per file), write4k 2500, chmod 500, touch 500, mkdir 803, unlink 3662,
# untar 522, rmtree 234; the judged steps' time 2.2x to 5.6x /tmp's. With
# W47-S02's write-back cache a step writes only when the 5 s syncer or the
# dirty cap falls in it (0 to 7 measured, about 70 for one sync), and the
# judged steps took 0.3x /tmp's time: the budgets allow two syncs a step
# and the wave's goal, twice /tmp.
WRITES = {"create": 200, "write4k": 200, "chmod": 200, "touch": 200, "mkdir": 200,
          "unlink": 200, "untar": 200, "rmtree": 200}
TIME_RATIO = {"kvm": 2, "tcg": 2}
LINE = re.compile(r"fsb: (\S+) (\S+) (\d+) (\d+) (\d+) (\d+) (\d+)\s*$")


def parse(path):
    rows = {}
    with open(path, encoding="utf-8", errors="replace") as f:
        for line in f:
            m = LINE.search(line.replace("\r", ""))
            if m and "echo" not in line:
                rows.setdefault(m[1], {})[m[2]] = [int(x) for x in m.groups()[2:]]
    return rows


STEPS = ["create", "write4k", "stat", "chmod", "touch", "mkdir", "unlink", "sync",
         "untar", "find", "fsync", "rmtree", "sync2"]


def main():
    host, ext2 = parse(sys.argv[1]), parse(sys.argv[2])
    status = judge("ext2", host, ext2, sys.argv[3])
    if len(sys.argv) > 4:
        ext4 = parse(sys.argv[4])
        status |= judge("ext4", host, ext4, sys.argv[3])
        side_by_side(ext2.get("ext2", {}), ext4.get("ext2", {}))
    return status


def side_by_side(old, new):
    """The two file systems' times, writes and flushes, step by step."""
    print(f"{'step':8} {'ext2 ms':>8} {'ext4 ms':>8} {'writes':>13} {'flushes':>13}")
    for step in STEPS:
        if step in old and step in new:
            o, n = old[step], new[step]
            print(f"{step:8} {o[0]:8} {n[0]:8} {o[2]:6} {n[2]:6} {o[3]:6} {n[3]:6}")


def judge(name, host, burrow, accel):
    ratio_budget = TIME_RATIO.get(accel, TIME_RATIO["tcg"])
    ext2, tmp = burrow.get("ext2", {}), burrow.get("tmp", {})
    if "done" not in ext2 or "done" not in tmp:
        print(f"FS BENCH FAIL: Burrow's runs on {name} did not finish")
        return 1
    hx, ht = host.get("host-ext4", {}), host.get("host-tmpfs", {})
    print(f"{'step':8} {name:>7} {'tmp':>7} {'writes':>6} {'budget':>6} {'disk ms':>7}"
          f" {'host ext4':>9} {'host tmpfs':>10}")
    bad, e_ms, t_ms = [], 0, 0
    for step in STEPS:
        e, t = ext2.get(step), tmp.get(step)
        if not e or not t:
            bad.append(f"{step}: missing")
            continue
        budget = WRITES.get(step)
        mark = ""
        if budget is not None:
            e_ms, t_ms = e_ms + e[0], t_ms + t[0]
            if e[2] > budget:
                bad.append(f"{step} {e[2]} writes over {budget}")
                mark = " over"
        print(f"{step:8} {e[0]:7} {t[0]:7} {e[2]:6} {budget if budget else '-':>6} {e[4]:7}"
              f" {hx.get(step, [0])[0]:9} {ht.get(step, [0])[0]:10}{mark}")
    ratio = e_ms / max(t_ms, 1)
    print(f"judged steps: {name} {e_ms} ms, /tmp {t_ms} ms: {ratio:.1f}x (budget {ratio_budget}x)")
    if ratio > ratio_budget:
        bad.append(f"time {ratio:.1f}x over {ratio_budget}x")
    if bad:
        print(f"FS BENCH FAIL [{name}]: " + "; ".join(bad))
        return 1
    print(f"FS BENCH PASS [{name}] (within the {accel} budgets)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
