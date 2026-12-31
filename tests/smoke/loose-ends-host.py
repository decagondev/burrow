#!/usr/bin/env python3
"""loose-ends-host.py - the host's side of make loose-ends-demo-smoke (M59,
W59-S05): logs in over ssh to the address that Burrow's own /etc/net.conf
gives it, starts a job with nohup, stops one with ^Z and leaves one in the
foreground, then kills its ssh client, as a closed laptop would. A second
login finds only the first job. Leaves its report in /tmp/demo-report and
/tmp/demo-done on Burrow, which the console's keys wait for. Prints "DEMO
HOST PASS" or "DEMO HOST FAIL" (exit 1).

Usage: loose-ends-host.py <host-port> <work-dir>
"""
import os
import subprocess
import sys
import time

import ssh
import sshchecks

NOHUP, STOPPED, FRONT = "3003", "3001", "3002"  # how long each job sleeps: its name in ps
GONE_S = 30


def jobs(h):
    """Which of the three jobs run on Burrow."""
    _, out = h.ssh("burrow", "ps | grep '[s]leep 300'; echo listed")
    return [n for n in (NOHUP, STOPPED, FRONT) if "sleep " + n in out], out


def main():
    port, work = int(sys.argv[1]), sys.argv[2]
    os.makedirs(work, exist_ok=True)
    h = ssh.Host(port, work)
    for f in (h.key, h.key + ".pub", h.known):
        if os.path.exists(f):
            os.remove(f)
    subprocess.run(["ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", h.key], check=True)
    if not ssh.wait_port(port):
        print("DEMO HOST FAIL: no ssh server on port %d" % port)
        return 1
    checks = []

    def check(name, good, detail):
        print("demo: %s %s" % (name, "ok" if good else "FAIL"))
        if not good:
            print("  " + str(detail).strip().replace("\n", "\n  "))
        checks.append(bool(good))

    ssh.setup(h, check)
    t = sshchecks._shell(h, "A", check)
    if t:
        t.send("nohup sleep %s > /dev/null 2>&1 &\r" % NOHUP)
        t.expect("SA> ")
        t.send("sleep %s\r" % STOPPED)
        t.expect("sleep " + STOPPED)
        time.sleep(1)
        t.send("\x1a")
        check("stopped", t.expect("Stopped", 30) is not None, t.text())
        t.send("sleep %s\r" % FRONT)
        t.expect("sleep " + FRONT)
        time.sleep(1)
        before, out = jobs(h)
        check("three-jobs", len(before) == 3, out)
        t.kill()  # the lid closes
        end = time.time() + GONE_S
        left, out = jobs(h)
        while left != [NOHUP] and time.time() < end:
            time.sleep(1)
            left, out = jobs(h)
        check("only-nohup-left", left == [NOHUP], out)
    report = "demo: the cut connection ended %s" % ("both jobs and left the one with nohup" if all(checks) else "wrong")
    st, out = h.ssh("burrow", "echo '%s' > /tmp/demo-report && touch /tmp/demo-done" % report)
    check("report", st == 0, out)
    print("DEMO HOST %s" % ("PASS" if all(checks) else "FAIL"))
    return 0 if all(checks) else 1


if __name__ == "__main__":
    sys.exit(main())
