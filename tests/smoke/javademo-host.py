#!/usr/bin/env python3
"""javademo-host.py - the host's side of make java-demo-smoke (W45-S09):
waits for the report tests/java/demo's burrow.demo.Report serves in Burrow
on port 8000 (reached through QEMU's hostfwd on 127.0.0.1:<port>) and
checks it: the user is burrow, Java is 25, the sha256 of what Burrow
fetched over HTTPS is that of <www>/big.bin (the file the host's TLS server
served), the pool used every CPU of the boot's <cpus>, and both counts are
the primes below 2,000,000 (148933, counted here). Then it asks for
/demo-done, which ends the program and its window. Prints
"javademo-host: <check> ok|FAIL" lines and "JAVADEMO HOST PASS" or
"JAVADEMO HOST FAIL: ..." (exit 1). Talks to 127.0.0.1 only.

Usage: javademo-host.py <port> <www-dir> <cpus>
"""
import hashlib
import json
import os
import sys
import time
import urllib.error
import urllib.request

WAIT_S = 1500  # boot, login, Maven's build and tests, X, then the program (TCG)
WINDOW_S = 10  # BUG-0330: the window stays up for the screendump
POLL_S = 3
LIMIT = 2000000  # Report.LIMIT


def primes_below(n):
    sieve = bytearray([1]) * n
    sieve[0:2] = b"\0\0"
    for i in range(2, int(n ** 0.5) + 1):
        if sieve[i]:
            sieve[i * i::i] = bytearray(len(range(i * i, n, i)))
    return sum(sieve)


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
        print("JAVADEMO HOST FAIL: no report from Burrow's port 8000 in %d s" % WAIT_S)
        return 1
    report = json.loads(body)
    with open(os.path.join(www, "big.bin"), "rb") as f:
        sha = hashlib.sha256(f.read()).hexdigest()
    want = primes_below(LIMIT)
    checks = [
        ("user", report.get("user") == "burrow", report.get("user")),
        ("java", str(report.get("java", "")).startswith("25"), report.get("java")),
        ("https sha256", report.get("sha256") == sha, report.get("sha256")),
        ("pool cpus", report.get("cpus") == cpus, report.get("cpus")),
        ("primes", report.get("primes") == want, report.get("primes")),
        ("pool primes", report.get("pool_primes") == want, report.get("pool_primes")),
    ]
    failed = []
    for name, good, detail in checks:
        print("javademo-host: %s %s" % (name, "ok" if good else "FAIL (%s)" % (detail,)))
        if not good:
            failed.append(name)
    # The program exits as it answers, so a dropped reply is no failure.
    time.sleep(WINDOW_S)
    get(port, "demo-done")
    if failed:
        print("JAVADEMO HOST FAIL: " + ", ".join(failed))
        return 1
    print("JAVADEMO HOST PASS (the report from burrow's Java %s: the HTTPS fetch, %d primes on one thread in %s ms"
          " and on %d CPUs in %s ms)" % (report["java"], want, report.get("one_ms"), cpus, report.get("pool_ms")))
    return 0


if __name__ == "__main__":
    sys.exit(main())
