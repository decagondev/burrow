#!/usr/bin/env python3
"""svc-host.py - the host's side of make svc-smoke (W38-S06): once svc has
started dropbear and httpd on Burrow, the host fetches httpd's page through
a hostfwd port (httpd runs as www on port 80 by its ambient capability),
logs in as burrow by password (a session with no capabilities) and as root
(a session holding only dropbear's bounding set, so chroot, whose
capability svc dropped, is refused even to root), then leaves the report in
/tmp/svc-report and /tmp/svc-done, which the console's keys wait for.
Prints "SVC HOST PASS" or "SVC HOST FAIL: ..." (exit 1).

Usage: svc-host.py <ssh-port> <http-port> <work-dir>
"""
import os
import sys
import time
import urllib.request

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from ssh import Host, wait_port  # noqa: E402

PAGE = "svc: httpd serves this page"
DROPBEAR_CAPS = "00000000200004e9"  # chown fowner kill setgid setuid net_bind_service audit_write


def fetch(port):
    end = time.time() + 120
    while time.time() < end:
        try:
            with urllib.request.urlopen("http://127.0.0.1:%d/" % port, timeout=20) as r:
                return r.read().decode(errors="replace")
        except OSError as e:
            last = str(e)
        time.sleep(2)
    return "no answer: " + last


def main():
    ssh_port, http_port, work = int(sys.argv[1]), int(sys.argv[2]), sys.argv[3]
    os.makedirs(work, exist_ok=True)
    h = Host(ssh_port, work)
    if os.path.exists(h.known):
        os.remove(h.known)
    if not wait_port(ssh_port):
        print("SVC HOST FAIL: dropbear never answered on port %d" % ssh_port)
        return 1
    checks = []

    def check(name, good, detail):
        print("svc-host: %s %s" % (name, "ok" if good else "FAIL"))
        if not good:
            print("  " + str(detail).strip().replace("\n", "\n  "))
        checks.append(bool(good))

    page = fetch(http_port)
    check("httpd-page", PAGE in page, page)
    st, out = h.ssh("burrow", "id -un; grep -E '^Cap(Eff|Bnd)' /proc/self/status", password="burrow")
    check("burrow-session", st == 0 and "burrow" in out and "CapEff:\t0000000000000000" in out
          and "CapBnd:\t" + DROPBEAR_CAPS in out, out)
    st, out = h.ssh("root", "grep CapEff /proc/self/status; chroot / /bin/true && echo chroot allowed || echo chroot refused",
                    password="root")
    check("root-session", st == 0 and "CapEff:\t" + DROPBEAR_CAPS in out and "chroot refused" in out, out)
    report = "svc: host checks done (%d of %d passed)" % (sum(checks), len(checks))
    st, out = h.ssh("root", "echo '%s' > /tmp/svc-report && touch /tmp/svc-done" % report, password="root")
    check("report", st == 0, out)
    if all(checks):
        print("SVC HOST PASS (httpd's page; burrow's session without capabilities; root's within dropbear's bounding set)")
        return 0
    print("SVC HOST FAIL: %d of %d checks failed" % (len(checks) - sum(checks), len(checks)))
    return 1


if __name__ == "__main__":
    sys.exit(main())
