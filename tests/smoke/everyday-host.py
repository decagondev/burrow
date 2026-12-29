#!/usr/bin/env python3
"""everyday-host.py - the host's side of the M56 demo (W56-S09, make
everyday-demo-smoke): the network printer, and the other machine from which
the desktop is watched over RDP. The RDP port here belongs to the tunnel's
far end (tests/wg/peer), so the picture comes through WireGuard; Burrow's
own card has no way in but ssh, which this script uses to say what it saw.
It watches an empty desktop, then the letter with its emoji appear, and
checks the page the printer kept.

Usage: everyday-host.py <build-dir> <ssh-port> <tunnel-rdp-port> <printer-port> <ipp-port> <work-dir>
Docs: docs/04-plan/waves/WAVE-56-everyday-pieces.md (S09)."""
import importlib
import os
import re
import sys

import pwg
from printers import Printer
from ssh import wait_port

remote = importlib.import_module("remote-host")
PASSWORD = remote.PASSWORD
EMOJI_PIXELS = 60  # of a 16-pixel face's yellow


def yellow(p):
    return p[0] > 225 and 150 < p[1] < 235 and p[2] < 120


class Demo(remote.Smoke):
    def face(self, name):
        """Whether the watched picture has the emoji's yellow in it."""
        if not self.bar_seen(name):
            return False
        rows = remote.png_rows("%s/%s.png" % (self.work, name))
        return sum(yellow(r[i:i + 3]) for r in rows for i in range(0, len(r), 3)) >= EMOJI_PIXELS

    def watch(self):
        found = lambda: re.search(r"certificate ([0-9a-f]{40})", self.root(remote.RD + "status")[1])
        self.check("remote-desktop", remote.until("on", 200, found), self.root(remote.RD + "status")[1])
        thumb = ":".join(re.findall("..", found().group(1)))
        client = None

        def connected():
            nonlocal client
            if client is None or client.poll() is not None:
                client = self.rdp(PASSWORD, "/cert:deny,fingerprint:sha1:" + thumb)
            return self.bar_seen("watched-before")
        self.check("desktop-through-the-tunnel", remote.until("bar", 200, connected), open(self.work + "/xfreerdp.log").read())
        self.check("no-letter-yet", not self.face("watched-before"))
        self.root("touch /tmp/demo-watched")
        self.check("letter-watched", remote.until("emoji", 120, lambda: self.face("watched-letter")), "no emoji in the picture")
        return client

    def page(self, printer):
        data = printer.kept(180)
        if not self.check("page-arrives", data[:4] == b"RaS2", self.root("tail -30 /var/log/cups/error_log")[1]):
            return
        pages = pwg.pages(data)
        p = pages[0]
        p.png(self.work + "/letter-page.png")
        seen = [p.rows[y][x:x + 3] for y in range(0, p.height, 4) for x in range(0, p.line, 12)] if p.depth == 3 else []
        ink, face = sum(max(s) < 90 for s in seen), sum(yellow(s) for s in seen)
        self.check("page", len(pages) == 1 and ink > 100 and face > 20, "%d page(s), %d dark and %d yellow places" % (len(pages), ink, face))
        # the printer stays on until CUPS has heard that it is done
        done = lambda: "office-1" in self.root("/opt/emu/bin/lpstat -W completed -o")[1]
        self.check("job-done", remote.until("the job", 60, done), self.root("/opt/emu/bin/lpstat -t")[1])

    def report(self):
        total = self.passed + self.failed
        self.root("touch /tmp/demo-watched /tmp/demo-seen; echo 'demo: host checks done (%d of %d passed)' > /tmp/demo-report" % (self.passed, total))
        print("EVERYDAY HOST %s (%d of %d checks)" % ("FAIL" if self.failed else "PASS", self.passed, total))
        return 1 if self.failed else 0


def main():
    build, work = os.path.abspath(sys.argv[1]), sys.argv[6]
    ssh_port, rdp_port, *printer_ports = map(int, sys.argv[2:6])
    os.makedirs(work, exist_ok=True)
    if os.path.exists(work + "/known_hosts"):
        os.remove(work + "/known_hosts")
    printer = Printer(build, work, "office", printer_ports, "image/pwg-raster", "-s", "10,10")
    if not wait_port(ssh_port):
        print("EVERYDAY HOST FAIL: dropbear never answered")
        return 1
    d, client = Demo(build, ssh_port, rdp_port, 0, work), None
    d.display()
    try:
        client = d.watch()
        d.page(printer)
        d.root("touch /tmp/demo-seen")
    except Exception as e:  # the console waits for the report whatever happened
        d.check("run", False, repr(e))
    finally:
        if client:
            client.terminate()
            client.wait()
        d.x.terminate()
        printer.off()
    return d.report()


if __name__ == "__main__":
    sys.exit(main())
