#!/usr/bin/env python3
"""webdav-server.py - a minimal WebDAV server over one host directory, for
rclone's webdav backend (W53-S05: `rclone sync` from Burrow to the host;
the test environment has no sftp-server, and Python's standard library has
no WebDAV). Serves OPTIONS, PROPFIND (depth 0 and 1), GET, HEAD, PUT,
MKCOL, DELETE and MOVE, which is what rclone's "other" vendor uses, with
file sizes and modification times. No locking, no authentication, no
properties written. Never touches a path outside <dir> (a request naming
one is 403), and binds only the address it is given.

Usage: webdav-server.py <port> <dir> [bind-address, default 127.0.0.1]
Docs: docs/04-plan/waves/WAVE-53-alpine-programs.md (S05).
"""
import email.utils
import http.server
import os
import shutil
import sys
import urllib.parse
from xml.sax.saxutils import escape

ROOT = os.path.realpath(sys.argv[2]) if len(sys.argv) > 2 else '.'


def local(url_path):
    """The file a URL path names under ROOT, or None outside it."""
    path = urllib.parse.unquote(urllib.parse.urlsplit(url_path).path)
    full = os.path.realpath(os.path.join(ROOT, path.lstrip('/')))
    return full if full == ROOT or full.startswith(ROOT + os.sep) else None


def entry(href, full):
    st = os.stat(full)
    is_dir = os.path.isdir(full)
    props = ['<D:resourcetype>%s</D:resourcetype>' % ('<D:collection/>' if is_dir else ''),
             '<D:getlastmodified>%s</D:getlastmodified>' % email.utils.formatdate(st.st_mtime, usegmt=True)]
    if not is_dir:
        props.append('<D:getcontentlength>%d</D:getcontentlength>' % st.st_size)
    return ('<D:response><D:href>%s</D:href><D:propstat><D:prop>%s</D:prop>'
            '<D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>' % (escape(href), ''.join(props)))


class DAV(http.server.SimpleHTTPRequestHandler):
    protocol_version = 'HTTP/1.1'

    def translate_path(self, path):
        return local(path) or os.path.join(ROOT, '\0forbidden')

    def reply(self, code, body=b'', ctype='text/plain'):
        self.send_response(code)
        self.send_header('Content-Type', ctype)
        self.send_header('Content-Length', str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def body(self):
        n = int(self.headers.get('Content-Length') or 0)
        return self.rfile.read(n) if n else b''

    def do_OPTIONS(self):
        self.send_response(200)
        self.send_header('DAV', '1')
        self.send_header('Allow', 'OPTIONS, PROPFIND, GET, HEAD, PUT, MKCOL, DELETE, MOVE')
        self.send_header('Content-Length', '0')
        self.end_headers()

    def do_PROPFIND(self):
        self.body()
        full = local(self.path)
        if full is None:
            return self.reply(403)
        if not os.path.exists(full):
            return self.reply(404)
        base = urllib.parse.urlsplit(self.path).path
        out = [entry(base, full)]
        if os.path.isdir(full) and self.headers.get('Depth', '1') != '0':
            for name in sorted(os.listdir(full)):
                href = base.rstrip('/') + '/' + urllib.parse.quote(name)
                out.append(entry(href + ('/' if os.path.isdir(os.path.join(full, name)) else ''),
                                 os.path.join(full, name)))
        xml = '<?xml version="1.0" encoding="utf-8"?><D:multistatus xmlns:D="DAV:">%s</D:multistatus>' % ''.join(out)
        self.reply(207, xml.encode(), 'application/xml; charset=utf-8')

    def do_PUT(self):
        full, data = local(self.path), self.body()
        if full is None:
            return self.reply(403)
        if not os.path.isdir(os.path.dirname(full)):
            return self.reply(409)
        with open(full, 'wb') as f:
            f.write(data)
        self.reply(201)

    def do_MKCOL(self):
        self.body()
        full = local(self.path)
        if full is None:
            return self.reply(403)
        if os.path.exists(full):
            return self.reply(405)
        if not os.path.isdir(os.path.dirname(full.rstrip(os.sep))):
            return self.reply(409)
        os.mkdir(full)
        self.reply(201)

    def do_DELETE(self):
        full = local(self.path)
        if full is None or full == ROOT:
            return self.reply(403)
        if not os.path.exists(full):
            return self.reply(404)
        shutil.rmtree(full) if os.path.isdir(full) else os.remove(full)
        self.reply(204)

    def do_MOVE(self):
        full = local(self.path)
        dest = local(self.headers.get('Destination', ''))
        if full is None or dest is None or full == ROOT:
            return self.reply(403)
        if not os.path.exists(full):
            return self.reply(404)
        existed = os.path.exists(dest)
        if existed and self.headers.get('Overwrite', 'T') == 'F':
            return self.reply(412)
        if existed and os.path.isdir(dest):
            shutil.rmtree(dest)
        os.replace(full, dest)
        self.reply(204 if existed else 201)

    def log_message(self, fmt, *args):
        sys.stderr.write('webdav: ' + fmt % args + '\n')


def main():
    if len(sys.argv) < 3:
        print(__doc__.strip().splitlines()[-2])
        return 2
    os.makedirs(ROOT, exist_ok=True)
    bind = sys.argv[3] if len(sys.argv) > 3 else '127.0.0.1'
    http.server.ThreadingHTTPServer((bind, int(sys.argv[1])), DAV).serve_forever()
    return 0


if __name__ == '__main__':
    sys.exit(main())
