#!/usr/bin/env python3
"""pydemo-host.py - the host's side of make python-demo-smoke (W29-S06):
waits for the report tests/py/demo.py serves in Burrow on port 8000
(reached through QEMU's hostfwd on 127.0.0.1:<port>) and checks it: the
user is burrow, Python is 3.14, the sha256 of what Burrow fetched over HTTPS
is that of <www>/big.bin (the file the host's TLS server served), and the
pool ran a worker per CPU of the boot's <cpus> with the sum the same task
gives here. Then it asks for /demo-done, which ends the script's server.
Prints "pydemo-host: <check> ok|FAIL" lines and "PYDEMO HOST PASS" or
"PYDEMO HOST FAIL: ..." (exit 1). Talks to 127.0.0.1 only.

Usage: pydemo-host.py <port> <www-dir> <cpus>
"""
import hashlib
import json
import os
import sys
import time
import urllib.error
import urllib.request

WAIT_S = 1200  # boot, login, the REPL, a venv with pip, then the script (TCG)
POLL_S = 3
sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "py"))
import demo  # noqa: E402  (the same task, so the sums can be compared)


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
        print("PYDEMO HOST FAIL: no report from Burrow's port 8000 in %d s" % WAIT_S)
        return 1
    report = json.loads(body)
    with open(os.path.join(www, "big.bin"), "rb") as f:
        sha = hashlib.sha256(f.read()).hexdigest()
    want_sum = sum(demo.spin(n)[0] for n in range(demo.TASKS))
    pool = report.get("pool", {})
    checks = [
        ("user", report.get("user") == "burrow", report.get("user")),
        ("python", str(report.get("python", "")).startswith("3.14."), report.get("python")),
        ("https sha256", report.get("sha256") == sha, report.get("sha256")),
        ("pool cpus", pool.get("cpus") == cpus, pool),
        ("pool sum", pool.get("sum") == want_sum, pool),
        ("pool workers", pool.get("workers", 0) >= 1, pool),
    ]
    failed = []
    for name, good, detail in checks:
        print("pydemo-host: %s %s" % (name, "ok" if good else "FAIL (%s)" % (detail,)))
        if not good:
            failed.append(name)
    if get(port, "demo-done") is None:
        failed.append("demo-done")
        print("pydemo-host: demo-done FAIL")
    if failed:
        print("PYDEMO HOST FAIL: " + ", ".join(failed))
        return 1
    print("PYDEMO HOST PASS (the report from burrow's Python: the HTTPS fetch, the pool on %d CPUs)" % cpus)
    return 0


if __name__ == "__main__":
    sys.exit(main())
