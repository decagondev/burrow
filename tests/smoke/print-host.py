#!/usr/bin/env python3
"""print-host.py - the host's side of make print-smoke (W56-S07): two
printers (CUPS's own ippeveprinter, built for the test by make cups), one
that takes only raster, prints on both sides and wants its backs turned,
and one that takes PDF. Over ssh it turns printing on, adds both by
address, and prints as burrow; then it reads what each printer kept: the
PDF byte for byte, the raster by pixel (pwg.py). A printer that is
switched off gets its job when it is back. Checked too: nothing runs
before `printing on`, cupsd listens on Burrow itself only, and a user may
print but not change printers.

Usage: print-host.py <build-dir> <ssh-port> <4 ports for the printers> <work-dir>
"""
import glob
import os
import shutil
import socket
import subprocess
import sys
import threading
import time

import pwg
from ssh import Host, wait_port

PRINTING = "/opt/emu/bin/printing "
ENV = "export PATH=$PATH:/opt/emu/bin; "
LISTENS = "cat /proc/net/tcp /proc/net/tcp6 | awk '$4 == \"0A\" && $2 ~ /:0277$/ { print $2 }' | sort | tr '\\n' ' '"
WHITE, RED, GREEN, BLUE = (255, 255, 255), (255, 0, 0), (0, 255, 0), (0, 0, 255)
LETTER, LANDSCAPE = (612, 792), (792, 612)


class Relay:
    """Burrow's way to a printer. QEMU brings Burrow's connections from the
    host's loopback, and there ippeveprinter answers only to the name
    localhost; Burrow calls it 10.0.2.2, so the request's Host line is
    changed on the way."""

    def __init__(self, port, to):
        self.port, self.to = port, to
        self.s = socket.socket()
        self.s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        self.s.bind(("127.0.0.1", port))
        self.s.listen(16)
        threading.Thread(target=self.serve, daemon=True).start()

    def serve(self):
        while True:
            try:
                a = self.s.accept()[0]
            except OSError:
                return
            try:
                b = socket.create_connection(("127.0.0.1", self.to), 5)
                b.settimeout(None)
            except OSError:
                a.close()
                continue
            old, new = (b"Host: %s:%d" % (n, p) for n, p in ((b"10.0.2.2", self.port), (b"localhost", self.to)))
            threading.Thread(target=self.pump, args=(a, b, old, new), daemon=True).start()
            threading.Thread(target=self.pump, args=(b, a, b"\0none", b""), daemon=True).start()

    @staticmethod
    def pump(a, b, old, new):
        try:
            while True:
                part = a.recv(65536)
                if not part:
                    break
                b.sendall(part.replace(old, new))
            b.shutdown(socket.SHUT_WR)
        except OSError:
            pass

    def close(self):
        self.s.shutdown(socket.SHUT_RDWR)
        self.s.close()


def pdf(pages):
    """A PDF: each page its size and squares of 100 points, (x, y from the top, colour)."""
    objs = [b"<< /Type /Catalog /Pages 2 0 R >>", None]
    kids = []
    for (w, h), squares in pages:
        draw = b"".join(b"%d %d %d rg %d %d 100 100 re f\n" % (c[0] // 255, c[1] // 255, c[2] // 255, x, h - y - 100) for x, y, c in squares)
        objs += [b"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %d %d] /Contents %d 0 R >>" % (w, h, len(objs) + 2),
                 b"<< /Length %d >>\nstream\n%sendstream" % (len(draw), draw)]
        kids.append(b"%d 0 R" % (len(objs) - 1))
    objs[1] = b"<< /Type /Pages /Count %d /Kids [%s] >>" % (len(kids), b" ".join(kids))
    out, at = b"%PDF-1.4\n", []
    for i, o in enumerate(objs, 1):
        at.append(len(out))
        out += b"%d 0 obj\n%s\nendobj\n" % (i, o)
    xref = len(out)
    out += b"xref\n0 %d\n0000000000 65535 f \n" % (len(objs) + 1) + b"".join(b"%010d 00000 n \n" % a for a in at)
    return out + b"trailer << /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n" % (len(objs) + 1, xref)


class Printer:
    def __init__(self, build, work, name, ports, formats, *more):
        self.spool, self.port = "%s/%s" % (work, name), ports[0]
        shutil.rmtree(self.spool, ignore_errors=True)
        os.makedirs(self.spool)
        self.log = open("%s/%s.log" % (work, name), "w")
        self.args = [build + "/cups-host/ippeveprinter", "-k", "-v", "-d", self.spool, "-f", formats, "-p", str(ports[1]),
                     "-n", "localhost", *more, name]
        self.env = dict(os.environ, LD_LIBRARY_PATH=build + "/emu-root/lib", HOME=work)
        self.seen, self.to = set(), ports[1]
        self.on()

    def on(self):
        self.p = subprocess.Popen(self.args, env=self.env, stdout=self.log, stderr=self.log)
        self.relay = Relay(self.port, self.to)

    def off(self):
        self.relay.close()
        self.p.kill()
        self.p.wait()

    def kept(self, seconds=60):
        """The next document it keeps, whole (its size stands still)."""
        end, size = time.time() + seconds, -1
        while time.time() < end:
            new = [f for f in glob.glob(self.spool + "/*") if (f, os.path.getmtime(f)) not in self.seen and os.path.isfile(f)]
            if new and os.path.getsize(new[0]) == size > 0:
                self.seen.add((new[0], os.path.getmtime(new[0])))  # its numbers start again when it does
                return open(new[0], "rb").read()
            size = os.path.getsize(new[0]) if new else -1
            time.sleep(1.5)
        return b""


class Smoke:
    def __init__(self, build, port, raster_ports, pdf_ports, work):
        self.h, self.work, self.failed, self.passed = Host(port, work), work, 0, 0
        self.raster = Printer(build, work, "raster", raster_ports, "image/pwg-raster", "-2", "-s", "10,10")
        self.pdf = Printer(build, work, "pdf", pdf_ports, "application/pdf,image/pwg-raster")

    def check(self, name, good, detail=""):
        print("print-host: %s %s" % (name, "ok" if good else "FAIL"), flush=True)
        if not good:
            print("  " + str(detail).strip()[-3000:].replace("\n", "\n  "), flush=True)
            self.failed += 1
        self.passed += bool(good)
        return good

    def root(self, command, stdin=None):
        return self.h.ssh("root", ENV + command, password="root", stdin=stdin)

    def burrow(self, command, stdin=None):
        return self.h.ssh("burrow", ENV + command, password="burrow", stdin=stdin)

    def why(self):
        return self.root("lpstat -t; tail -40 /var/log/cups/error_log")[1]

    def pages(self, name, want):
        """The raster printer's next document as pages; kept as PNGs for a look."""
        data = self.raster.kept()
        if not self.check(name + "-arrives", data[:4] == b"RaS2", self.why()):
            return None
        got = pwg.pages(data)
        for i, p in enumerate(got, 1):
            p.png("%s/%s-%d.png" % (self.work, name, i))
        return got if self.check(name + "-pages", len(got) == want, "%d pages, not %d" % (len(got), want)) else None

    def squares(self, name, page, want):
        got = [page.at(x, y) for x, y, _ in want]
        self.check(name, all(all(abs(a - b) <= 3 for a, b in zip(g, w[2])) for g, w in zip(got, want)), "%s, not %s" % (got, want))

    def turn_on(self):
        st, out = self.root(PRINTING + "status; " + LISTENS)
        self.check("off-by-default", out.split() == ["printing:", "off"], out)
        st, out = self.root(PRINTING + "on")
        self.check("on", st == 0 and "printing: on" in out, out + self.root("tail -20 /var/log/messages /var/log/cups/error_log")[1])
        out = self.root(LISTENS)[1]
        self.check("only-here", out.split() and all(a.split(":")[0] in ("0100007F", "0" * 24 + "01000000") for a in out.split()), out)
        for name, p in (("raster", self.raster), ("pdf", self.pdf)):
            st, out = self.root(PRINTING + "add %s ipp://10.0.2.2:%d/ipp/print" % (name, p.port))
            if not self.check("add-" + name, st == 0, out + self.why()):
                raise RuntimeError("no printer to go on with")
        st, out = self.burrow("/opt/emu/sbin/lpadmin -x pdf < /dev/null; lpstat -e")
        self.check("user-may-not-change", "Forbidden" in out and "pdf\nraster" in out, out)
        st, out = self.burrow("wget -O - http://localhost:631/")
        self.check("web-page", "CUPS" in out, out)

    def documents(self):
        doc = pdf([(LETTER, [(100, 100, RED), (400, 600, BLUE)]), (LETTER, [(100, 100, GREEN)]), (LANDSCAPE, [(50, 50, RED)])])
        self.burrow("cat > /tmp/doc.pdf", stdin=doc.decode("latin-1"))
        st, out = self.burrow("lp -d pdf /tmp/doc.pdf")
        got = self.pdf.kept()
        self.check("pdf-unchanged", got == doc, "%d bytes, not %d\n%s%s" % (len(got), len(doc), out, self.why()))

        self.burrow("lp -o sides=two-sided-long-edge /tmp/doc.pdf")
        got = self.pages("duplex", 3)
        if got:
            self.squares("front", got[0], [(150, 150, RED), (450, 650, BLUE), (300, 400, WHITE), (90, 150, WHITE), (150, 210, WHITE)])
            # the printer asks for backs turned round: the square is at the other corner
            self.squares("back-turned", got[1], [(612 - 150, 792 - 150, GREEN), (150, 150, WHITE)])
            self.check("back-says-so", got[0].transform == (1, 1) and got[1].transform == (-1, -1), [p.transform for p in got])
            # landscape: its left edge along the top, 50 points in from the paper's right and top
            self.squares("landscape-turned", got[2], [(612 - 100, 100, RED), (100, 100, WHITE)])

        self.burrow("lp -n 2 -o page-ranges=2-3 /tmp/doc.pdf")
        got = self.pages("copies", 4)
        if got:
            self.squares("ranges", got[0], [(150, 150, GREEN)])
            self.squares("second-copy", got[2], [(150, 150, GREEN)])

        self.burrow("printf 'Gr\\303\\274\\303\\237e aus dem Bau \\360\\237\\230\\200 \\346\\227\\245\\346\\234\\254\\n' | lp -t letter")
        got = self.pages("text", 1)
        if got:
            top = b"".join(got[0].rows[:got[0].height // 4])
            self.check("text-drawn", sum(1 for b in top if b < 128) > 500, "a white page")

    def queued(self):
        self.raster.off()
        self.burrow("lp /tmp/doc.pdf")
        time.sleep(20)
        st, out = self.burrow("lpstat -o; lpstat -p raster")
        self.check("waits", "raster-" in out and "disabled" not in out, out)
        self.raster.on()
        self.pages("later", 3)

    def run(self):
        self.turn_on()
        self.documents()
        self.queued()
        st, out = self.root(PRINTING + "off; sleep 1; pidof cupsd; ls /etc/svc; " + LISTENS)
        self.check("off", "printing: off" in out and "cupsd" not in out and ":0277" not in out, out)
        st, out = self.root(PRINTING + "on; lpstat -e; " + PRINTING + "remove pdf; lpstat -e; " + PRINTING + "off")
        self.check("queues-kept", out.split().count("raster") == 2, out)


def main():
    build, port, work = os.path.abspath(sys.argv[1]), int(sys.argv[2]), sys.argv[7]
    os.makedirs(work, exist_ok=True)
    if os.path.exists(work + "/known_hosts"):
        os.remove(work + "/known_hosts")
    if not wait_port(port):
        print("PRINT HOST FAIL: dropbear never answered")
        return 1
    s = Smoke(build, port, [int(p) for p in sys.argv[3:5]], [int(p) for p in sys.argv[5:7]], work)
    try:
        s.run()
    except Exception as e:  # the console waits for the report whatever happened
        s.check("run", False, repr(e))
    finally:
        for p in (s.raster, s.pdf):
            p.off()
    total = s.passed + s.failed
    s.root("echo 'print: host checks done (%d of %d passed)' > /tmp/print-report" % (s.passed, total))
    print("PRINT HOST %s (%d of %d checks)" % ("FAIL" if s.failed else "PASS", s.passed, total))
    return 1 if s.failed else 0


if __name__ == "__main__":
    sys.exit(main())
