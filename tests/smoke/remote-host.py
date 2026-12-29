#!/usr/bin/env python3
"""remote-host.py - the host's side of make remote-smoke (W56-S06). Over
ssh it turns Burrow's remote desktop on and off, and it looks at the
desktop the ways a person would: with xfreerdp (build/emu-root's, on an
Xvfb of the host) and with a VNC client through an ssh tunnel (rfb.py). At
each desktop it finds dwm's bar by colour, opens a terminal and types a
line that must arrive. Checked too: nothing listens before `on` and after
`off`; a wrong password is refused by both; the certificate has the
thumbprint `status` shows; VNC is on loopback only.
First the desktop without a monitor, then the screen startx shows, which
burrow starts on the console when /tmp/rd-startx is there.

Usage: remote-host.py <build-dir> <ssh-port> <rdp-port> <vnc-port> <work-dir>
"""
import os
import re
import struct
import subprocess
import sys
import time
import zlib

import rfb
from ssh import Host, wait_port

BAR = (0x00, 0x55, 0x77)  # dwm's selected colour (user/x11/dwm-config.h)
PASSWORD = "door-key-9"
RD = "/opt/emu/bin/remote-desktop "
# the listeners of the two ports, from /proc/net/tcp: 0100007F is 127.0.0.1
PORTS = ("cat /proc/net/tcp /proc/net/tcp6 | awk '$4 == \"0A\" && $2 ~ /:(0D3D|170C)$/ { print $2 }' | "
         "sed 's/0D3D/3389/; s/170C/5900/; s/^0100007F/127.0.0.1/' | sort | tr '\\n' ' '")


def png_rows(path):
    """xshot's PNG (RGB, filter 0) as rows."""
    b, at, data = open(path, "rb").read(), 8, b""
    while at < len(b):
        n, kind = struct.unpack(">I4s", b[at:at + 8])
        if kind == b"IHDR":
            w, h = struct.unpack(">II", b[at + 8:at + 16])
        if kind == b"IDAT":
            data += b[at + 8:at + 8 + n]
        at += 12 + n
    data = zlib.decompress(data)
    return [data[y * (3 * w + 1) + 1:(y + 1) * (3 * w + 1)] for y in range(h)]


def near_bar(row, run=20, off=6):
    """Whether 20 pixels in a row are the bar's colour, give or take RemoteFX's rounding."""
    n = 0
    for i in range(0, len(row), 3):
        n = n + 1 if all(abs(row[i + k] - BAR[k]) <= off for k in range(3)) else 0
        if n == run:
            return True
    return False


def until(what, seconds, f):
    end = time.time() + seconds
    while time.time() < end:
        if f():
            return True
        time.sleep(1)
    return False


class Smoke:
    def __init__(self, build, ssh_port, rdp_port, vnc_port, work):
        self.build, self.rdp_port, self.vnc_port, self.work = build, rdp_port, vnc_port, work
        self.h, self.failed, self.passed = Host(ssh_port, work), 0, 0
        self.lib = dict(os.environ, LD_LIBRARY_PATH=build + "/emu-root/lib", HOME=work)

    def check(self, name, good, detail=""):
        print("remote-host: %s %s" % (name, "ok" if good else "FAIL"), flush=True)
        if not good:
            print("  " + str(detail).strip()[-3000:].replace("\n", "\n  "), flush=True)
            self.failed += 1
        self.passed += bool(good)
        return good

    def root(self, command, stdin=None):
        return self.h.ssh("root", command, password="root", stdin=stdin)

    def display(self):
        for n in range(100, 140):
            if not os.path.exists("/tmp/.X%d-lock" % n):
                break
        self.x = subprocess.Popen(["Xvfb", ":%d" % n, "-screen", "0", "1200x900x24"], stderr=subprocess.DEVNULL)
        self.lib["DISPLAY"] = ":%d" % n
        time.sleep(2)

    def rdp(self, password, *more):
        log = open(self.work + "/xfreerdp.log", "w")
        return subprocess.Popen([self.build + "/emu-root/bin/xfreerdp", "/v:127.0.0.1:%d" % self.rdp_port, "/u:burrow",
                                 "/p:" + password, "/log-level:WARN"] + list(more), env=self.lib, stdout=log, stderr=log)

    def bar_seen(self, name):
        path = self.work + "/%s.png" % name
        subprocess.run([self.build + "/x11-root/bin/xshot", path], env=self.lib, capture_output=True)
        return os.path.exists(path) and any(near_bar(row) for row in png_rows(path)[:20])

    def xdo(self, *args):
        subprocess.run(["xdotool"] + list(args), env=dict(os.environ, DISPLAY=self.lib["DISPLAY"]), capture_output=True)

    def arrives(self, name, word):
        """The file the typed line makes, and whose it is."""
        self.last = ""

        def there():
            self.last = self.root("cat /tmp/by-%s; stat -c %%U /tmp/by-%s" % (word, word))[1]
            return self.last.split() == [word, "burrow"]
        self.check(name, until(name, 60, there), self.last)

    def rdp_session(self, name):
        thumb = re.search(r"certificate ([0-9a-f]{40})", self.root(RD + "status")[1])
        if not self.check(name + "-thumbprint", thumb, self.root(RD + "status; svc status")[1]):
            return
        c = self.rdp(PASSWORD, "/cert:deny,fingerprint:sha1:" + ":".join(re.findall("..", thumb.group(1))))
        seen = until("bar", 60, lambda: c.poll() is None and self.bar_seen(name))
        self.check(name + "-dwm", seen, open(self.work + "/xfreerdp.log").read())
        self.xdo("mousemove", "400", "400")
        self.xdo("key", "alt+shift+Return")
        time.sleep(5)
        self.xdo("type", "--delay", "60", "echo %s > /tmp/by-%s" % (name, name))
        self.xdo("key", "Return")
        self.arrives(name + "-typed", name)
        self.bar_seen(name)  # the picture kept for a look
        if os.environ.get("REMOTE_LAG"):
            self.lag()
        c.terminate()
        c.wait()

    def lag(self):
        """How long after a key the picture changes (REMOTE_LAG=1, by hand)."""
        path, took = self.work + "/lag.png", []
        time.sleep(3)
        for _ in range(15):
            self.bar_seen("lag")
            was, t = open(path, "rb").read(), time.time()
            self.xdo("key", "a")
            while time.time() - t < 5:
                self.bar_seen("lag")
                if open(path, "rb").read() != was:
                    break
            took.append(round(time.time() - t, 2))
            time.sleep(1.5)
        print("remote-host: lag %s" % took, flush=True)
        self.xdo("key", "ctrl+u")
        time.sleep(2)
        shots, t = [], time.time()
        typing = subprocess.Popen(["xdotool", "type", "--delay", "60", "b" * 60], env=dict(os.environ, DISPLAY=self.lib["DISPLAY"]))
        while time.time() - t < 12:
            self.bar_seen("lag")
            shots.append((round(time.time() - t, 2), b"".join(png_rows(path)[30:])))  # below dwm's bar and its clock
            if typing.poll() is not None and not hasattr(typing, "ended"):
                typing.ended = shots[-1][0]
        last = max(i for i in range(1, len(shots)) if shots[i][1] != shots[i - 1][1])
        print("remote-host: 60 keys typed in %s s, the picture complete after %s s, %d pictures"
              % (typing.ended, shots[last][0], len({b for _, b in shots})), flush=True)
        self.xdo("key", "ctrl+u")

    def refusals(self):
        c = self.rdp("wrong-" + PASSWORD, "/cert:ignore")
        try:
            status = c.wait(60)
        except subprocess.TimeoutExpired:
            c.kill()
            status = 0
        log = open(self.work + "/xfreerdp.log").read()
        self.check("rdp-wrong-password", status != 0 and "LOGON_FAILURE" in log or "AUTHENTICATION_FAILED" in log, log)

    def vnc(self):
        st, out = self.root(RD + "vnc on; " + PORTS)
        found = re.search(r"password (\S{8})", out)
        if not self.check("vnc-on", found, out):
            return
        until("5900", 30, lambda: ":5900" in self.root(PORTS)[1])
        self.check("vnc-loopback", self.root(PORTS)[1].split() and "127.0.0.1:5900" in self.root(PORTS)[1].split(), self.root(PORTS)[1])
        args = ["ssh", "-N", "-p", str(self.h.port), "-L", "127.0.0.1:%d:127.0.0.1:5900" % self.vnc_port] + self.h._common()
        env = dict(os.environ, SSH_ASKPASS=self.h.askpass, SSH_ASKPASS_REQUIRE="force", DISPLAY=":0")
        tunnel = subprocess.Popen(args + ["-o", "PubkeyAuthentication=no", "root@127.0.0.1"], env=env, stdin=subprocess.DEVNULL)
        time.sleep(8)
        try:
            try:
                rfb.Rfb(self.vnc_port, "wrong")
                self.check("vnc-wrong-password", False, "let in")
            except rfb.Refused as e:
                self.check("vnc-wrong-password", "wrong password" in str(e), e)
            v = rfb.Rfb(self.vnc_port, found.group(1))
            rows = v.screen()
            self.check("vnc-dwm", bytes([BAR[2], BAR[1], BAR[0], 0]) * 20 in b"".join(bytes(r) for r in rows[:20]), rows[5][:80].hex())
            v.type("echo vnc > /tmp/by-vnc\n")
            self.arrives("vnc-typed", "vnc")
        except (OSError, rfb.Refused, AssertionError) as e:
            self.check("vnc-session", False, repr(e) + self.root("tail -20 /var/log/messages")[1])
        tunnel.terminate()

    def run(self):
        st, out = self.root(RD + "status; " + PORTS)
        self.check("off-by-default", out.split() == ["remote-desktop:", "off"], out)
        st, out = self.root("echo short | " + RD + "on --headless")
        self.check("short-password", st != 0 and "8 characters" in out, out)
        st, out = self.root(RD + "on --headless 1024x700 burrow", stdin=PASSWORD + "\n")
        self.check("headless-on", st == 0 and "port 3389" in out, out)
        self.check("rdp-listens", until("3389", 60, lambda: ":3389" in self.root(PORTS)[1]), self.root("svc status; tail -20 /var/log/messages")[1])
        st, out = self.root("for s in remote-rdp remote-session; do p=$(svc status $s | sed -n 's/.* pid \\([0-9]*\\).*/\\1/p'); "
                            "grep -E 'Uid|CapEff|Seccomp:' /proc/$p/status; done; stat -c '%U %a %n' /etc/remote-desktop/*")
        self.check("not-root", out.count("Uid:\t1000\t1000\t1000\t1000") == 2 and out.count("Seccomp:\t2") == 1
                   and "burrow 600 /etc/remote-desktop/sam" in out, out)
        self.refusals()
        self.rdp_session("headless")
        self.vnc()
        st, out = self.root(RD + "on burrow; touch /tmp/rd-startx")
        self.check("screen-on", st == 0 and "startx" in out, out)
        self.check("startx", until("X", 90, lambda: "X0" in self.root("ls /tmp/.X11-unix")[1]), "no X on :0")
        until("3389", 30, lambda: ":3389" in self.root(PORTS)[1])
        self.rdp_session("screen")
        self.root("pkill dwm")
        st, out = self.root(RD + "off; sleep 1; ls /etc/svc; " + PORTS)
        self.check("off", st == 0 and "remote-" not in out.replace("remote-desktop: off", "") and ":3389" not in out and ":5900" not in out, out)

    def report(self):
        total = self.passed + self.failed
        self.root("echo 'remote: host checks done (%d of %d passed)' > /tmp/rd-report; touch /tmp/rd-startx /tmp/rd-done; pkill dwm" % (self.passed, total))
        print("REMOTE HOST %s (%d of %d checks)" % ("FAIL" if self.failed else "PASS", self.passed, total))
        return 1 if self.failed else 0


def main():
    build, work = os.path.abspath(sys.argv[1]), sys.argv[5]
    ssh_port, rdp_port, vnc_port = map(int, sys.argv[2:5])
    os.makedirs(work, exist_ok=True)
    for old in ("known_hosts",):
        if os.path.exists(os.path.join(work, old)):
            os.remove(os.path.join(work, old))
    if not wait_port(ssh_port):
        print("REMOTE HOST FAIL: dropbear never answered")
        return 1
    s = Smoke(build, ssh_port, rdp_port, vnc_port, work)
    s.display()
    try:
        s.run()
    except Exception as e:  # the console waits for the report whatever happened
        s.check("run", False, repr(e))
    finally:
        s.x.terminate()
    return s.report()


if __name__ == "__main__":
    sys.exit(main())
