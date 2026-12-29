#!/usr/bin/env python3
"""printers.py - printers for the print smokes (W56-S07, S08): CUPS's own
ippeveprinter, built for the test by make cups, on the host's loopback,
and the relay that brings Burrow's connections to it. Used by
print-host.py and print-programs.py.
Docs: docs/04-plan/waves/WAVE-56-everyday-pieces.md (S07, S08)."""
import glob
import os
import shutil
import socket
import subprocess
import threading
import time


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
