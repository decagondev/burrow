#!/usr/bin/env python3
"""crate-registry.py - a crate registry on the host (W54-S03, make
rust-smoke): serves the tree scripts/rust-crates.py made as cargo's sparse
protocol asks for it. /index/config.json names this server, by the Host the
request came to, as where crates are downloaded; /index/<path> is a crate's
index file; /crates/<name>/<version>/download the crate. /bad/index/ is the
same registry with one byte of every crate changed, which cargo must refuse.
A missing file is 404. Logs one line per request, so the smoke can check
what was served. Listens on 127.0.0.1 only (QEMU's user network brings
Burrow's 10.0.2.2 here), reads only <dir>, never writes.

Usage: crate-registry.py <port> <dir>
Docs: docs/04-plan/waves/WAVE-54-rust.md (S03).
"""
import http.server
import json
import os
import re
import sys

ROOT = ""
SAFE = re.compile(r"^(index/[a-z0-9_/-]+|crates/[A-Za-z0-9_-]+/[0-9A-Za-z.+-]+/download)$")


class Handler(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def do_GET(self):
        path = self.path.lstrip("/")
        bad = path.startswith("bad/")
        path = path.removeprefix("bad/")
        if path == "index/config.json":
            dl = "http://%s%s/crates" % (self.headers["Host"], "/bad" if bad else "")
            return self.answer(200, json.dumps({"dl": dl}).encode())
        file = os.path.join(ROOT, path)
        if not SAFE.match(path) or ".." in path or not os.path.isfile(file):
            return self.answer(404, b"")
        with open(file, "rb") as f:
            data = f.read()
        if bad and path.startswith("crates/"):
            data = data[:-1] + bytes([data[-1] ^ 1])
        return self.answer(200, data)

    def answer(self, status, data):
        self.send_response(status)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def log_message(self, fmt, *args):
        sys.stdout.write("%s\n" % (fmt % args))
        sys.stdout.flush()


def main():
    global ROOT
    port, ROOT = int(sys.argv[1]), os.path.abspath(sys.argv[2])
    http.server.ThreadingHTTPServer(("127.0.0.1", port), Handler).serve_forever()


if __name__ == "__main__":
    main()
