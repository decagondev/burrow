#!/usr/bin/env python3
"""oci-registry.py - a read-only OCI registry for W41's tests (W41-S01):
serves the images scripts/pod-images.py fetched (~/.cache/burrow-pod/images/
<name>/manifest.json and blobs/sha256/<hex>) as the distribution API's GETs
and HEADs, so podman pulls `<host>:<port>/<name>:latest` (or by digest)
without the internet: /v2/ (200), /v2/<name>/manifests/<latest|digest>,
/v2/<name>/blobs/<digest>, /v2/_catalog, /v2/<name>/tags/list. Plain HTTP
(podman's --tls-verify=false); with --tls CERT KEY, HTTPS. Logs each request
to stderr. Never writes anything.

Usage: tests/smoke/oci-registry.py <port> [--images DIR] [--tls CERT KEY]
Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S01).
"""
import hashlib
import http.server
import json
import os
import re
import ssl
import sys

MANIFEST = 'application/vnd.oci.image.manifest.v1+json'


class Registry(http.server.BaseHTTPRequestHandler):
    images = ''

    def send(self, code, body=b'', ctype='application/json', digest=None):
        self.send_response(code)
        self.send_header('Content-Type', ctype)
        self.send_header('Content-Length', str(len(body)))
        self.send_header('Docker-Distribution-API-Version', 'registry/2.0')
        if digest:
            self.send_header('Docker-Content-Digest', digest)
        self.end_headers()
        if self.command != 'HEAD':
            self.wfile.write(body)

    def error(self, code, what):
        self.send(code, json.dumps({'errors': [{'code': what, 'message': what}]}).encode())

    def names(self):
        return sorted(n for n in os.listdir(self.images) if os.path.exists(os.path.join(self.images, n, 'manifest.json')))

    def do_GET(self):
        path = self.path.split('?')[0]
        if path in ('/v2', '/v2/'):
            return self.send(200, b'{}')
        if path == '/v2/_catalog':
            return self.send(200, json.dumps({'repositories': self.names()}).encode())
        m = re.fullmatch(r'/v2/([a-z0-9._/-]+)/(manifests|blobs|tags)/([A-Za-z0-9._:-]+)', path)
        if not m or m.group(1) not in self.names():
            return self.error(404, 'NAME_UNKNOWN')
        name, kind, ref = m.groups()
        d = os.path.join(self.images, name)
        if kind == 'tags':
            return self.send(200, json.dumps({'name': name, 'tags': ['latest']}).encode())
        if kind == 'manifests':
            raw = open(os.path.join(d, 'manifest.json'), 'rb').read()
            digest = 'sha256:' + hashlib.sha256(raw).hexdigest()
            if ref not in ('latest', digest):
                return self.error(404, 'MANIFEST_UNKNOWN')
            return self.send(200, raw, MANIFEST, digest)
        blob = os.path.join(d, 'blobs', 'sha256', ref.split(':')[-1])
        if not ref.startswith('sha256:') or not os.path.exists(blob):
            return self.error(404, 'BLOB_UNKNOWN')
        return self.send(200, open(blob, 'rb').read(), 'application/octet-stream', ref)

    do_HEAD = do_GET

    def log_message(self, fmt, *args):
        sys.stderr.write('oci-registry: %s\n' % (fmt % args))


def main():
    args = sys.argv[1:]
    port = int(args.pop(0))
    images, tls = os.path.expanduser('~/.cache/burrow-pod/images'), None
    while args:
        a = args.pop(0)
        if a == '--images':
            images = args.pop(0)
        elif a == '--tls':
            tls = (args.pop(0), args.pop(0))
    Registry.images = images
    srv = http.server.ThreadingHTTPServer(('0.0.0.0', port), Registry)
    if tls:
        ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        ctx.load_cert_chain(*tls)
        srv.socket = ctx.wrap_socket(srv.socket, server_side=True)
    print('oci-registry: serving %s on %d%s' % (', '.join(Registry.names(Registry)), port, ' (TLS)' if tls else ''), flush=True)
    srv.serve_forever()


if __name__ == '__main__':
    main()
