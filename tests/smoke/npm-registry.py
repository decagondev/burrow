#!/usr/bin/env python3
"""npm-registry.py - a static npm registry on the host (W31-S05, make
node-npm-smoke): serves the tarballs scripts/npm-packages.sh fetched (and
any other <name>-<version>.tgz in the directory, such as one the smoke packs)
the way registry.npmjs.org does for npm install: GET /<name> is the package
document, made here from each tarball's package.json with its dist.tarball
URL under <base-url>, dist.integrity (sha512) and dist.shasum (sha1);
GET /<name>/-/<file>.tgz is the tarball. Anything else is 404. Logs one line
per request. Listens on 127.0.0.1 only, reads only <dir>, never writes.

Usage: npm-registry.py <port> <dir> <base-url>
       (base-url as Burrow reaches it, e.g. http://host:<port>)
"""
import base64
import hashlib
import http.server
import json
import os
import re
import sys
import tarfile
import urllib.parse

TGZ = re.compile(r'^(?P<name>.+)-(?P<version>\d+\.\d+\.\d+[^/]*)\.tgz$')


def tarballs(root):
    """{name: {version: path}} of the tarballs in root."""
    out = {}
    for f in sorted(os.listdir(root)):
        m = TGZ.match(f)
        if m:
            out.setdefault(m['name'], {})[m['version']] = os.path.join(root, f)
    return out


def manifest(path):
    with tarfile.open(path) as t:
        member = next(m for m in t.getmembers() if m.name.endswith('/package.json') and m.name.count('/') == 1)
        return json.load(t.extractfile(member))


def document(name, versions, base):
    """The package document npm reads for name: every version we hold."""
    out = {'name': name, 'versions': {}, 'dist-tags': {}}
    for version, path in versions.items():
        data = open(path, 'rb').read()
        pkg = manifest(path)
        pkg['dist'] = {
            'tarball': f'{base}/{name}/-/{os.path.basename(path)}',
            'integrity': 'sha512-' + base64.b64encode(hashlib.sha512(data).digest()).decode(),
            'shasum': hashlib.sha1(data).hexdigest(),
        }
        out['versions'][version] = pkg
    latest = max(versions, key=lambda v: [int(x) for x in re.findall(r'\d+', v)[:3]])
    out['dist-tags']['latest'] = latest
    return out


def main():
    port, root, base = int(sys.argv[1]), sys.argv[2], sys.argv[3].rstrip('/')

    class Handler(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            path = urllib.parse.unquote(self.path.split('?')[0]).lstrip('/')
            held = tarballs(root)
            body, kind = None, 'application/json'
            if path in held:
                body = json.dumps(document(path, held[path], base)).encode()
            elif '/-/' in path:
                name, _, file = path.partition('/-/')
                if name in held and os.path.join(root, file) in held[name].values():
                    body, kind = open(os.path.join(root, file), 'rb').read(), 'application/octet-stream'
            if body is None:
                self.send_response(404)
                self.end_headers()
                return
            self.send_response(200)
            self.send_header('Content-Type', kind)
            self.send_header('Content-Length', str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, fmt, *args):
            print('npm-registry: ' + fmt % args, flush=True)

    http.server.ThreadingHTTPServer(('127.0.0.1', port), Handler).serve_forever()


if __name__ == '__main__':
    main()
