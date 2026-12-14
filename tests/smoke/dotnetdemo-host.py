#!/usr/bin/env python3
"""dotnetdemo-host.py - the host's side of make dotnet-demo-smoke (W48-S10):
waits for the report tests/dotnet/demo's Demo.Web serves in Burrow on port
8000 (reached through QEMU's hostfwd on 127.0.0.1:<port>) and checks it:
the user is burrow, .NET is 10, the sha256 of what Burrow fetched over
HTTPS is that of <www>/big.bin (the file the host's TLS server served), a
worker ran for each of the boot's <cpus>, and both counts are the primes
below 2,000,000 (148933, counted here). Then it waits until Demo.Web's
/seen lists "ps" and "view" (demo.ps1 checked the report, Demo.View showed
it agreed) and asks for /demo-done, which ends the server and so the view.
Prints "dotnetdemo-host: <check> ok|FAIL" lines and "DOTNETDEMO HOST PASS"
or "DOTNETDEMO HOST FAIL: ..." (exit 1). Talks to 127.0.0.1 only.

Usage: dotnetdemo-host.py <port> <www-dir> <cpus>
Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S10).
"""
import hashlib
import json
import os
import sys
import time
import urllib.error
import urllib.request

WAIT_S = 1800  # boot, login, the build and tests, X, then the server's work
SEEN_S = 600   # then demo.ps1 and the view
POLL_S = 3
LIMIT = 2000000  # Primes.Limit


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


def wait_for(port, path, seconds, good=lambda body: True):
    until = time.monotonic() + seconds
    while time.monotonic() < until:
        body = get(port, path)
        if body is not None and good(body):
            return body
        time.sleep(POLL_S)
    return None


def main():
    port, www, cpus = int(sys.argv[1]), sys.argv[2], int(sys.argv[3])
    body = wait_for(port, "report.json", WAIT_S)
    if body is None:
        print("DOTNETDEMO HOST FAIL: no report from Burrow's port 8000 in %d s" % WAIT_S)
        return 1
    report = json.loads(body)
    with open(os.path.join(www, "big.bin"), "rb") as f:
        sha = hashlib.sha256(f.read()).hexdigest()
    want = primes_below(LIMIT)
    checks = [
        ("user", report.get("user") == "burrow", report.get("user")),
        ("dotnet", str(report.get("dotnet", "")).startswith("10."), report.get("dotnet")),
        ("https sha256", report.get("sha256") == sha, report.get("sha256")),
        ("cpus", report.get("cpus") == cpus, report.get("cpus")),
        ("workers", report.get("threads") == cpus, report.get("threads")),
        ("primes", report.get("sequential") == want, report.get("sequential")),
        ("parallel primes", report.get("parallel") == want, report.get("parallel")),
    ]
    failed = []
    for name, good, detail in checks:
        print("dotnetdemo-host: %s %s" % (name, "ok" if good else "FAIL (%s)" % (detail,)))
        if not good:
            failed.append(name)
    seen = wait_for(port, "seen", SEEN_S, lambda b: {"ps", "view"} <= set(b.decode().split()))
    print("dotnetdemo-host: seen %s" % ("ok" if seen else "FAIL"))
    if not seen:
        failed.append("seen by demo.ps1 and the view")
    # The server stops as it answers, so a dropped reply is no failure.
    get(port, "demo-done")
    if failed:
        print("DOTNETDEMO HOST FAIL: " + ", ".join(failed))
        return 1
    print("DOTNETDEMO HOST PASS (the report from burrow's .NET %s: the HTTPS fetch, %d primes on one thread in %s ms"
          " and on %d CPUs in %s ms, checked by PowerShell and shown by Avalonia)"
          % (report["dotnet"], want, report.get("sequential_ms"), cpus, report.get("parallel_ms")))
    return 0


if __name__ == "__main__":
    sys.exit(main())
