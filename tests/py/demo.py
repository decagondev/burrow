"""demo.py - the M29 demo's script (W29-S06, make python-demo-smoke).

Run by burrow, a user logged in on go-unix.img, as
    python3 /mnt/demo.py <http-port> <tls-port>
It fetches the test CA from the host's http.server (10.0.2.2, "host" in
/etc/hosts) and then big.bin from the host's TLS server with that CA,
noting its sha256; runs a multiprocessing pool with a worker per CPU over a
CPU-bound task (forkserver, 3.14's default); then serves a JSON report on
port 8000, which the host fetches through hostfwd
(tests/smoke/pydemo-host.py), until the host asks for /demo-done. Prints
"demo: <step> ..." lines and "demo: all ok"; any failure raises with a
traceback and exit status 1. Never listens beyond port 8000, never writes
outside the current user's /tmp files. Docs: WAVE-29-python.md.
"""
import getpass
import hashlib
import http.server
import json
import multiprocessing as mp
import os
import ssl
import sys
import threading
import urllib.request

SERVE_PORT = 8000
SERVE_WAIT_S = 300  # the host polls from boot; TCG is slow
TASKS = 16
TASK_LOOPS = 20000


def get(url, ctx=None):
    with urllib.request.urlopen(url, timeout=60, context=ctx) as r:
        return r.read()


def spin(n):
    """A CPU-bound task: a sum that takes the same work in every worker."""
    total = 0
    for i in range(TASK_LOOPS):
        total += (i * n) % 7
    return total, os.getpid()


def fetch(port, tlsport):
    ca = get(f"http://host:{port}/ca.pem")
    path = "/tmp/demo-%d-ca.pem" % os.getuid()
    with open(path, "wb") as f:
        f.write(ca)
    ctx = ssl.create_default_context(cafile=path)
    body = get(f"https://host:{tlsport}/big.bin", ctx)
    sha = hashlib.sha256(body).hexdigest()
    print("demo: https big.bin %d bytes" % len(body), flush=True)
    return sha


def pool():
    cpus = len(os.sched_getaffinity(0))
    with mp.Pool(cpus) as p:
        results = p.map(spin, range(TASKS))
    total = sum(r for r, _ in results)
    pids = len({pid for _, pid in results})
    print("demo: pool of %d on %d CPUs, %d tasks" % (cpus, cpus, TASKS), flush=True)
    return {"cpus": cpus, "sum": total, "workers": pids}


def serve(report):
    done = threading.Event()
    body = json.dumps(report).encode()

    class Handler(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            if self.path == "/report.json":
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)
                return
            self.send_response(200 if self.path == "/demo-done" else 404)
            self.send_header("Content-Length", "0")
            self.end_headers()
            if self.path == "/demo-done":
                done.set()

        def log_message(self, fmt, *args):
            pass

    server = http.server.ThreadingHTTPServer(("0.0.0.0", SERVE_PORT), Handler)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    print("demo: serving the report on %d" % SERVE_PORT, flush=True)
    if not done.wait(SERVE_WAIT_S):
        raise SystemExit("demo: the host never asked for /demo-done")
    server.shutdown()
    print("demo: the host fetched the report", flush=True)


def main():
    port, tlsport = int(sys.argv[1]), int(sys.argv[2])
    report = {"user": getpass.getuser(), "python": sys.version.split()[0]}
    report["sha256"] = fetch(port, tlsport)
    report["pool"] = pool()
    serve(report)
    print("demo: all ok", flush=True)


if __name__ == "__main__":
    main()
