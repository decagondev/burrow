#!/usr/bin/env python3
"""pod-bench-host.py - the host's half of make pod-bench (W41-S10): once the
guest's two pages answer through QEMU's forwards (<pub-port> to the
container published as 8080, <plain-port> to busybox httpd on 8090), times
<n> sequential fetches of each, alternating, and prints
"pod round trip container <ms> plain <ms>" (the mean); then /done answers
on <host-port>, which the guest waits for.
Usage: pod-bench-host.py <host-port> <pub-port> <plain-port> [n] [seconds]
Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S10)."""
import http.server
import sys
import threading
import time
import urllib.request

port, pub, plain = int(sys.argv[1]), int(sys.argv[2]), int(sys.argv[3])
n = int(sys.argv[4]) if len(sys.argv) > 4 else 50
seconds = int(sys.argv[5]) if len(sys.argv) > 5 else 900
done = threading.Event()


class Page(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path != "/done" or not done.is_set():
            self.send_error(404)
            return
        body = b"pod: timed\n"
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *a):
        pass


def get(p):
    return urllib.request.urlopen("http://127.0.0.1:%d/" % p, timeout=10).read()


srv = http.server.ThreadingHTTPServer(("0.0.0.0", port), Page)
threading.Thread(target=srv.serve_forever, daemon=True).start()
deadline = time.time() + seconds
while time.time() < deadline:
    try:
        if b"pod bench page" in get(pub) and b"pod bench page" in get(plain):
            break
    except OSError:
        pass
    time.sleep(1)
else:
    sys.exit("POD BENCH FAIL: the guest's pages never answered")
spent = {pub: 0.0, plain: 0.0}
for _ in range(n):
    for p in (pub, plain):
        t = time.perf_counter()
        get(p)
        spent[p] += time.perf_counter() - t
print("pod round trip container %.2f plain %.2f ms" % (spent[pub] * 1000 / n, spent[plain] * 1000 / n), flush=True)
done.set()
time.sleep(20)  # the guest's /done
