#!/usr/bin/env python3
"""pod-host.py - the host's half of make pod-smoke's network boot (W41-S07):
serves "pod: outside page" on <host-port> (containers reach it through
netavark's masquerade as 10.0.2.2), fetches the published container's page
through <fwd-port> (QEMU's hostfwd to the guest's 8080, which podman
publishes to the container's 8000) until it comes or the time runs out,
and then answers /done, which the guest waits for. Prints POD HOST PASS or
FAIL. Usage: pod-host.py <fwd-port> <host-port> [seconds]
Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S07)."""
import http.server
import sys
import threading
import time
import urllib.request

fwd, port = int(sys.argv[1]), int(sys.argv[2])
seconds = int(sys.argv[3]) if len(sys.argv) > 3 else 600
done = threading.Event()


class Page(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path == "/done" and not done.is_set():
            self.send_error(404)
            return
        body = b"pod: the host fetched it\n" if self.path == "/done" else b"pod: outside page\n"
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *a):
        pass


srv = http.server.ThreadingHTTPServer(("0.0.0.0", port), Page)
threading.Thread(target=srv.serve_forever, daemon=True).start()
deadline = time.time() + seconds
got = ""
while time.time() < deadline and "pod published page" not in got:
    try:
        got = urllib.request.urlopen("http://127.0.0.1:%d/" % fwd, timeout=3).read().decode()
    except Exception:
        time.sleep(1)
if "pod published page" in got:
    print("POD HOST PASS (the published container's page through the published port)", flush=True)
    done.set()
    time.sleep(seconds)  # the outside page stays up until pod-smoke.sh ends
    sys.exit(0)
print("POD HOST FAIL: the published container's page never came through port %d (last: %r)" % (fwd, got))
sys.exit(1)
