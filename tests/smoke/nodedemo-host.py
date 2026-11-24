#!/usr/bin/env python3
"""nodedemo-host.py - the host's side of make node-demo-smoke (W31-S06):
waits for the report tests/node/demo.js serves in Burrow on port 8000
(reached through QEMU's hostfwd on 127.0.0.1:<port>) and checks it: the
user is burrow, Node is 24, the sha256 of what Burrow fetched over HTTPS is
that of <www>/big.bin (the file the host's TLS server served), the pool ran
a worker per CPU of the boot's <cpus> with the sum the same task gives
(its closed form here), and the npm-installed semver and native addon
answered. Then it asks for /demo-done, which ends the script's server.
Prints "nodedemo-host: <check> ok|FAIL" lines and "NODEDEMO HOST PASS" or
"NODEDEMO HOST FAIL: ..." (exit 1). Talks to 127.0.0.1 only.

Usage: nodedemo-host.py <port> <www-dir> <cpus>
"""
import hashlib
import json
import os
import sys
import time
import urllib.error
import urllib.request

WAIT_S = 1200  # boot, login, npm install with node-gyp, then the script (TCG)
POLL_S = 3
TASKS = 16  # demo.js's TASKS and TASK_LOOPS
TASK_LOOPS = 5000000


def spin(n):
    """demo.js's spin(n), the sum of (i * n) % 7 for i below TASK_LOOPS,
    by its period of 7."""
    whole, rest = divmod(TASK_LOOPS, 7)
    return whole * sum((i * n) % 7 for i in range(7)) + sum((i * n) % 7 for i in range(rest))


def get(port, path):
    try:
        with urllib.request.urlopen(f"http://127.0.0.1:{port}/{path}", timeout=10) as r:
            return r.read()
    except (OSError, urllib.error.URLError):
        return None


def main():
    port, www, cpus = int(sys.argv[1]), sys.argv[2], int(sys.argv[3])
    until = time.monotonic() + WAIT_S
    body = None
    while body is None and time.monotonic() < until:
        body = get(port, "report.json")
        if body is None:
            time.sleep(POLL_S)
    if body is None:
        print("NODEDEMO HOST FAIL: no report from Burrow's port 8000 in %d s" % WAIT_S)
        return 1
    report = json.loads(body)
    with open(os.path.join(www, "big.bin"), "rb") as f:
        sha = hashlib.sha256(f.read()).hexdigest()
    pool, pkgs = report.get("pool", {}), report.get("packages", {})
    checks = [
        ("user", report.get("user") == "burrow", report.get("user")),
        ("node", str(report.get("node", "")).startswith("v24."), report.get("node")),
        ("https sha256", report.get("sha256") == sha, report.get("sha256")),
        ("pool cpus", pool.get("cpus") == cpus, pool),
        ("pool workers", pool.get("workers") == min(cpus, TASKS), pool),
        ("pool sum", pool.get("sum") == sum(spin(n) for n in range(TASKS)), pool),
        ("semver", pkgs.get("semver") is True, pkgs),
        ("addon add", pkgs.get("add") == 42, pkgs),
        ("addon hello", str(pkgs.get("hello", "")).startswith("burrow-addon: built by g++ 14."), pkgs),
    ]
    failed = []
    for name, good, detail in checks:
        print("nodedemo-host: %s %s" % (name, "ok" if good else "FAIL (%s)" % (detail,)))
        if not good:
            failed.append(name)
    if get(port, "demo-done") is None:
        failed.append("demo-done")
        print("nodedemo-host: demo-done FAIL")
    if failed:
        print("NODEDEMO HOST FAIL: " + ", ".join(failed))
        return 1
    print("NODEDEMO HOST PASS (the report from burrow's Node: the HTTPS fetch, a pool of %d workers in %s ms,"
          " semver and the addon from npm)" % (pool["workers"], pool.get("ms")))
    return 0


if __name__ == "__main__":
    sys.exit(main())
