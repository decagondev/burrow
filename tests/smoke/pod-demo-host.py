#!/usr/bin/env python3
"""pod-demo-host.py - the host's half of make pod-demo-smoke (W41-S10, M41):
serves "pod demo: outside page" on <host-port> (containers reach it as
10.0.2.2), and for each <name>=<fwd-port> fetches the guest's published
container through QEMU's hostfwd until its page says "pod demo <name>";
once a name's page came, /done/<name> answers, which the guest waits for.
Prints POD DEMO HOST PASS when every name was fetched, else FAIL lines.
Usage: pod-demo-host.py <host-port> <seconds> <name>=<fwd-port>...
Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S10)."""
import http.server
import sys
import threading
import time
import urllib.request

port, seconds = int(sys.argv[1]), int(sys.argv[2])
fwds = dict((a.split("=")[0], int(a.split("=")[1])) for a in sys.argv[3:])
fetched = set()
lock = threading.Lock()


class Page(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        name = self.path[len("/done/"):] if self.path.startswith("/done/") else None
        with lock:
            ready = name in fetched
        if name is not None and not ready:
            self.send_error(404)
            return
        body = ("pod demo: the host fetched %s\n" % name if name else "pod demo: outside page\n").encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *a):
        pass


def fetch(name, fwd, deadline):
    want = "pod demo %s" % name
    while time.time() < deadline:
        try:
            got = urllib.request.urlopen("http://127.0.0.1:%d/" % fwd, timeout=5).read().decode(errors="replace")
            if want in got:
                print("POD DEMO HOST ok   %s through port %d: %s" % (name, fwd, got.strip()), flush=True)
                with lock:
                    fetched.add(name)
                return
        except OSError:
            pass
        time.sleep(1)


srv = http.server.ThreadingHTTPServer(("0.0.0.0", port), Page)
threading.Thread(target=srv.serve_forever, daemon=True).start()
deadline = time.time() + seconds
ts = [threading.Thread(target=fetch, args=(n, f, deadline), daemon=True) for n, f in fwds.items()]
for t in ts:
    t.start()
for t in ts:
    t.join()
missing = sorted(set(fwds) - fetched)
for n in missing:
    print("POD DEMO HOST FAIL %s: never fetched through port %d" % (n, fwds[n]))
if missing:
    sys.exit(1)
time.sleep(5)  # the guest's last /done
print("POD DEMO HOST PASS (%s fetched through their published ports)" % ", ".join(sorted(fetched)))
