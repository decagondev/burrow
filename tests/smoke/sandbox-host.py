#!/usr/bin/env python3
"""sandbox-host.py - the host's side of the M38 demo (W38-S07,
tests/smoke/sandbox-demo.sh): once svc has started dropbear and httpd, the
host fetches httpd's page and then its compromised CGI program
(/cgi-bin/pwn), whose page must show every step refused (a shell by
pledge, /etc/shadow by the permission bits, /srv/notes.txt by httpd's
Landlock domain, a socket by pledge); then it logs in as root over ssh,
where the session holds only dropbear's bounding set and setting the clock
(CAP_SYS_TIME, which svc dropped) is refused even to root (busybox
date says "can't set date" and still exits 0). It saves the
CGI's page and the session's output in <out-dir>, leaves the report in
/tmp/sandbox-report and /tmp/sandbox-done for the console's keys, and
prints "SANDBOX HOST PASS" or "SANDBOX HOST FAIL: ..." (exit 1).

Usage: sandbox-host.py <ssh-port> <http-port> <work-dir> <out-dir>
"""
import os
import sys
import time
import urllib.request

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from ssh import Host, wait_port  # noqa: E402

PAGE = "svc: httpd serves this page"
DROPBEAR_CAPS = "00000000200004e9"  # chown fowner kill setgid setuid net_bind_service audit_write
EACCES, ENOSYS = 13, 38
CGI_STEPS = {  # each step of cgipwn and the errno its refusal gives
    "execve /bin/sh": ENOSYS,       # pledge: the execpromises lack exec ("error")
    "open /etc/shadow": EACCES,     # the permission bits: root's 0600
    "open /srv/notes.txt": EACCES,  # Landlock: outside the domain svc gave httpd
    "socket inet": ENOSYS,          # pledge: the execpromises lack inet
}


def fetch(port, path):
    end, last = time.time() + 120, ""
    while time.time() < end:
        try:
            with urllib.request.urlopen("http://127.0.0.1:%d%s" % (port, path), timeout=20) as r:
                return r.read().decode(errors="replace")
        except OSError as e:
            last = str(e)
        time.sleep(2)
    return "no answer: " + last


def main():
    ssh_port, http_port, work, out = int(sys.argv[1]), int(sys.argv[2]), sys.argv[3], sys.argv[4]
    os.makedirs(work, exist_ok=True)
    os.makedirs(out, exist_ok=True)
    h = Host(ssh_port, work)
    if os.path.exists(h.known):
        os.remove(h.known)
    if not wait_port(ssh_port):
        print("SANDBOX HOST FAIL: dropbear never answered on port %d" % ssh_port)
        return 1
    checks = []

    def check(name, good, detail):
        print("sandbox-host: %s %s" % (name, "ok" if good else "FAIL"))
        if not good:
            print("  " + str(detail).strip().replace("\n", "\n  "))
        checks.append(bool(good))

    page = fetch(http_port, "/")
    check("httpd-page", PAGE in page, page)
    cgi = fetch(http_port, "/cgi-bin/pwn")
    open(os.path.join(out, "cgi.txt"), "w").write(cgi)
    for name, want in CGI_STEPS.items():
        check("cgi " + name, "cgipwn: %s errno %d\n" % (name, want) in cgi, cgi)
    check("cgi done", "cgipwn: done" in cgi and "shell ran" not in cgi, cgi)
    st, sess = h.ssh("root", "grep -E '^Cap(Eff|Bnd)' /proc/self/status; date -s '2031-01-02 03:04:05' 2>&1 >/dev/null"
                     " | grep -q 'can.t set' && echo clock refused || echo clock set", password="root")
    open(os.path.join(out, "ssh.txt"), "w").write(sess)
    check("root-session", st == 0 and "CapBnd:\t" + DROPBEAR_CAPS in sess and "clock refused" in sess, sess)
    report = "sandbox: host checks done (%d of %d passed)" % (sum(checks), len(checks))
    st, msg = h.ssh("root", "echo '%s' > /tmp/sandbox-report && touch /tmp/sandbox-done" % report, password="root")
    check("report", st == 0, msg)
    if all(checks):
        print("SANDBOX HOST PASS (httpd's page; every step of the CGI refused; root's session cannot set the clock)")
        return 0
    print("SANDBOX HOST FAIL: %d of %d checks failed" % (len(checks) - sum(checks), len(checks)))
    return 1


if __name__ == "__main__":
    sys.exit(main())
