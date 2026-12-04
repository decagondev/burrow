#!/usr/bin/env python3
"""go-proxy.py - a Go module proxy on the host (W43-S03, make golang-smoke):
serves the tree scripts/go-modules.sh made ($module/@v/list, .info, .mod,
.zip) the way GOPROXY's protocol asks for it: GET /<path> is that file, a
missing one is 404 (the go command then says the module is not found).
Logs one line per request, so the smoke can check every zip was served.
Listens on 127.0.0.1 only (QEMU's user network brings Burrow's 10.0.2.2
here), reads only <dir>, never writes.

Usage: go-proxy.py <port> <dir>
Docs: docs/04-plan/waves/WAVE-43-go-toolchain.md.
"""
import functools
import http.server
import sys


class Handler(http.server.SimpleHTTPRequestHandler):
    def list_directory(self, path):  # a proxy lists nothing
        self.send_error(404)
        return None

    def log_message(self, fmt, *args):
        sys.stdout.write("%s\n" % (fmt % args))
        sys.stdout.flush()


def main():
    port, root = int(sys.argv[1]), sys.argv[2]
    handler = functools.partial(Handler, directory=root)
    http.server.ThreadingHTTPServer(("127.0.0.1", port), handler).serve_forever()


if __name__ == "__main__":
    main()
