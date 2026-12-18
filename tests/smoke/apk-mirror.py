#!/usr/bin/env python3
"""apk-mirror.py - serves the Alpine package cache to apk in W52's tests
(W52-S01), as tests/smoke/oci-registry.py serves images to podman.

The cache that scripts/apk-mirror.py fills (~/.cache/burrow-apk) is laid out
as Alpine's CDN is, so a repository line `http://<host>:<port>/v3.25/main`
reaches its APKINDEX.tar.gz and packages. GET and HEAD of a regular file
under the root answer 200 with its bytes; anything else (a directory, a
missing file, a path that leaves the root) is 404. Every request is logged
to stderr as `apk-mirror: <method> <path> <status>`, so a smoke can count
what apk fetched. Plain HTTP; with --tls CERT KEY, HTTPS. Never writes.

Usage: tests/smoke/apk-mirror.py <port> [--root DIR] [--tls CERT KEY]
Docs: docs/04-plan/waves/WAVE-52-alpine-containers.md (S01).
"""
import http.server
import os
import ssl
import sys
import urllib.parse


def resolve(root, url_path):
    """The file under root that url_path names, or None."""
    path = urllib.parse.unquote(url_path.split('?', 1)[0])
    parts = [p for p in path.split('/') if p]
    if any(p in ('.', '..') or '\\' in p for p in parts):
        return None
    full = os.path.join(root, *parts) if parts else root
    real = os.path.realpath(full)
    if os.path.commonpath([real, os.path.realpath(root)]) != os.path.realpath(root):
        return None
    return full if os.path.isfile(full) else None


class Mirror(http.server.BaseHTTPRequestHandler):
    root = ''

    def do_GET(self):
        f = resolve(self.root, self.path)
        if f is None:
            body, code, ctype = b'not in the mirror\n', 404, 'text/plain'
        else:
            body, code, ctype = open(f, 'rb').read(), 200, 'application/octet-stream'
        self.send_response(code)
        self.send_header('Content-Type', ctype)
        self.send_header('Content-Length', str(len(body)))
        self.end_headers()
        if self.command != 'HEAD':
            self.wfile.write(body)
        sys.stderr.write('apk-mirror: %s %s %d\n' % (self.command, self.path, code))
        sys.stderr.flush()

    do_HEAD = do_GET

    def log_message(self, fmt, *args):
        pass  # do_GET logs each request once, in a form smokes grep


def serve(port, root, tls=None):
    Mirror.root = root
    srv = http.server.ThreadingHTTPServer(('0.0.0.0', port), Mirror)
    if tls:
        ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        ctx.load_cert_chain(*tls)
        srv.socket = ctx.wrap_socket(srv.socket, server_side=True)
    return srv


def main():
    args = sys.argv[1:]
    port = int(args.pop(0))
    root, tls = os.path.expanduser('~/.cache/burrow-apk'), None
    while args:
        a = args.pop(0)
        if a == '--root':
            root = args.pop(0)
        elif a == '--tls':
            tls = (args.pop(0), args.pop(0))
        else:
            sys.exit('apk-mirror: unknown argument %s' % a)
    srv = serve(port, root, tls)
    print('apk-mirror: serving %s on %d%s' % (root, port, ' (TLS)' if tls else ''), flush=True)
    srv.serve_forever()


if __name__ == '__main__':
    main()
