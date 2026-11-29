#!/usr/bin/env python3
"""jail-host.py - the host's half of make jail-smoke (W39-S07): serves the
outside page on <host-port> (jail b fetches it through bridge0's
masquerade, as 10.0.2.2) and fetches jail a's page through <fwd-port>
(QEMU's hostfwd to the guest's 8090, published to jail a's 80) until it
comes or the time runs out. Prints JAIL HOST PASS or FAIL lines.
Usage: jail-host.py <fwd-port> <host-port>
Docs: docs/04-plan/waves/WAVE-39-jails.md (S07)."""
import http.server
import sys
import threading
import time
import urllib.request

fwd, port = int(sys.argv[1]), int(sys.argv[2])


class Page(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        body = b"outside page\n"
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *a):
        print("served", self.client_address[0], flush=True)


srv = http.server.ThreadingHTTPServer(("0.0.0.0", port), Page)
threading.Thread(target=srv.serve_forever, daemon=True).start()
deadline = time.time() + 240
got = ""
while time.time() < deadline and "jail a page" not in got:
    try:
        got = urllib.request.urlopen("http://127.0.0.1:%d/" % fwd, timeout=3).read().decode()
    except Exception:
        time.sleep(1)
if "jail a page" in got:
    print("JAIL HOST PASS (jail a's page through the published port)")
    time.sleep(60)  # the outside page stays up for jail b
    sys.exit(0)
print("JAIL HOST FAIL: jail a's page never came through port %d (last: %r)" % (fwd, got))
sys.exit(1)
