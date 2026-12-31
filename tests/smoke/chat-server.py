#!/usr/bin/env python3
"""chat-server.py - a small chat service for make chat-smoke (W60-S01):
what Slack's or Teams' page asks of a browser, without the internet.
Serves tests/smoke/chat/ over HTTPS on 127.0.0.1:<port> (what is not there,
from <outdir>), a WebSocket at /ws, and files at /upload and /files/<n>.

Each page joins with {"t":"join","last":N}; it is sent every message after
N, so a page whose connection was cut misses nothing. The host answers the
messages a page types (REPLIES), and cuts the connection once, after the
first answer, with a message written while the page is away: the page must
come back by itself and get it. A page's own findings arrive as
{"t":"check","name":...,"ok":...,"info":...} and are printed as
"check <name> ok|not-ok <info>" for the smoke to read. {"t":"signal"}
messages are passed to the other pages as they are (calls, W60-S05); with
--peer one of those is tests/smoke/call_peer.py, the far end of a call.

Never listens beyond loopback, never keeps anything but the files sent to
it, in <outdir>.

Usage: chat-server.py <port> <outdir> <cert.pem> <key.pem> [--peer]
Docs: docs/04-plan/waves/WAVE-60-chat-and-calls.md (S01).
"""
import base64
import hashlib
import http.server
import json
import os
import socket
import ssl
import struct
import sys
import threading
import time

PAGES = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'chat')
TYPES = {'.html': 'text/html; charset=utf-8', '.js': 'text/javascript', '.json': 'application/json', '.png': 'image/png', '.wav': 'audio/wav'}
WS_GUID = '258EAFA5-E914-47DA-95CA-C5AB0DC85B11'
OP_TEXT, OP_CLOSE, OP_PING, OP_PONG = 1, 8, 9, 10
HANDSHAKE_S = 30
MAX_FILE = 64 << 20
AWAY_S = 1.0  # how long after the cut the missed message is written
REPLIES = {'hello from burrow': 'Hello Burrow \U0001F44B from the host'}
MISSED = 'written while you were away'
# the demo's (W60-S10): its answer, and then a call that rings
RING_AFTER = {'on my way': 'Good, I am calling you'}


def say(*words):
    print(*words, flush=True)


class Room:
    """The messages, and the pages there are."""

    def __init__(self):
        self.lock = threading.Lock()
        self.messages = []
        self.pages = []
        self.cut = False

    def join(self, page, last):
        with self.lock:
            self.pages.append(page)
            missed = self.messages[last:]
        say('join after', last, 'missed', len(missed))
        for m in missed:
            page.send(m)

    def leave(self, page):
        with self.lock:
            if page in self.pages:
                self.pages.remove(page)

    def post(self, who, text):
        with self.lock:
            m = {'t': 'msg', 'n': len(self.messages) + 1, 'who': who, 'text': text}
            self.messages.append(m)
            pages = list(self.pages)
        say('message', m['n'], who + ':', text)
        for p in pages:
            p.send(m)

    def pass_on(self, page, m):
        with self.lock:
            others = [p for p in self.pages if p is not page]
        for p in others:
            p.send(m)

    def answer(self, page, text):
        if text in RING_AFTER:
            self.post('host', RING_AFTER[text])
            time.sleep(AWAY_S)
            page.send({'t': 'signal', 'ring': True})
            return
        reply = REPLIES.get(text)
        if reply is None:
            return
        self.post('host', reply)
        if not self.cut:
            self.cut = True
            say('cutting the connection')
            self.leave(page)
            page.cut()
            time.sleep(AWAY_S)
            self.post('host', MISSED)


ROOM = Room()


class Page:
    """One WebSocket (RFC 6455), its server side."""

    def __init__(self, sock, rfile):
        self.sock, self.rfile, self.lock = sock, rfile, threading.Lock()

    def frame(self, op, data):
        n = len(data)
        head = bytes([0x80 | op])
        if n < 126:
            head += bytes([n])
        elif n < 65536:
            head += struct.pack('>BH', 126, n)
        else:
            head += struct.pack('>BQ', 127, n)
        with self.lock:
            try:
                self.sock.sendall(head + data)
            except OSError:
                pass  # its reader sees the end and leaves

    def send(self, m):
        self.frame(OP_TEXT, json.dumps(m).encode())

    def cut(self):
        """The end without a goodbye, as a lost network gives."""
        try:
            self.sock.shutdown(socket.SHUT_RDWR)
        except OSError:
            pass

    def read_frame(self):
        def exactly(n):
            b = self.rfile.read(n)
            if len(b) < n:
                raise EOFError
            return b
        b0, b1 = exactly(2)
        n = b1 & 0x7F
        if n == 126:
            n, = struct.unpack('>H', exactly(2))
        elif n == 127:
            n, = struct.unpack('>Q', exactly(8))
        if not b1 & 0x80:
            raise EOFError  # a client's frames are masked
        mask, data = exactly(4), exactly(n)
        long_mask = (mask * (n // 4 + 1))[:n]
        plain = (int.from_bytes(data, 'big') ^ int.from_bytes(long_mask, 'big')).to_bytes(n, 'big')
        return b0 & 0x80, b0 & 0x0F, plain

    def messages(self):
        text = b''
        while True:
            fin, op, data = self.read_frame()
            if op == OP_CLOSE:
                self.frame(OP_CLOSE, data[:2])
                return
            if op == OP_PING:
                self.frame(OP_PONG, data)
            elif op in (0, OP_TEXT):
                text += data
                if fin:
                    yield json.loads(text)
                    text = b''


class Handler(http.server.BaseHTTPRequestHandler):
    protocol_version = 'HTTP/1.1'
    out = ''

    def log_message(self, fmt, *args):
        print(fmt % args, file=sys.stderr, flush=True)

    def reply(self, code, ctype, body):
        self.send_response(code)
        self.send_header('Content-Type', ctype)
        self.send_header('Content-Length', str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        path = self.path.split('?')[0]
        if path == '/ws':
            return self.websocket()
        if path.startswith('/files/'):
            return self.file(os.path.join(self.out, os.path.basename(path)), 'application/octet-stream')
        name = os.path.basename(path) or 'index.html'
        where = PAGES if os.path.exists(os.path.join(PAGES, name)) else self.out
        self.file(os.path.join(where, name), TYPES.get(os.path.splitext(name)[1], 'application/octet-stream'))

    def file(self, path, ctype):
        try:
            with open(path, 'rb') as f:
                self.reply(200, ctype, f.read())
        except OSError:
            self.reply(404, 'text/plain', b'not here\n')

    def do_POST(self):
        n = int(self.headers.get('Content-Length', 0))
        if self.path != '/upload' or n > MAX_FILE:
            return self.reply(400, 'text/plain', b'no\n')
        data = self.rfile.read(n)
        digest = hashlib.sha256(data).hexdigest()
        name = 'file-' + digest[:12]
        with open(os.path.join(self.out, name), 'wb') as f:
            f.write(data)
        say('file', name, len(data), digest)
        self.reply(200, 'application/json', json.dumps({'url': '/files/' + name, 'sha256': digest}).encode())

    def websocket(self):
        key = self.headers.get('Sec-WebSocket-Key', '')
        self.send_response(101)
        self.send_header('Upgrade', 'websocket')
        self.send_header('Connection', 'Upgrade')
        self.send_header('Sec-WebSocket-Accept', base64.b64encode(hashlib.sha1((key + WS_GUID).encode()).digest()).decode())
        self.end_headers()
        self.wfile.flush()
        self.close_connection = True
        self.connection.settimeout(None)
        page = Page(self.connection, self.rfile)
        try:
            for m in page.messages():
                self.take(page, m)
        except (EOFError, OSError, ValueError):
            pass
        ROOM.leave(page)
        say('page gone')

    def take(self, page, m):
        kind = m.get('t')
        if kind == 'join':
            ROOM.join(page, int(m.get('last', 0)))
        elif kind == 'say':
            ROOM.post('burrow', str(m['text']))
            threading.Thread(target=ROOM.answer, args=(page, str(m['text'])), daemon=True).start()
        elif kind == 'check':
            say('check', m['name'], 'ok' if m['ok'] else 'not-ok', m.get('info', ''))
        elif kind == 'signal':
            ROOM.pass_on(page, m)


class Server(http.server.ThreadingHTTPServer):
    daemon_threads = True

    def get_request(self):
        sock, addr = self.socket.accept()
        sock.settimeout(HANDSHAKE_S)
        return self.ctx.wrap_socket(sock, server_side=True, do_handshake_on_connect=False), addr

    def handle_error(self, request, client_address):
        print('connection:', sys.exc_info()[1], file=sys.stderr, flush=True)


def main():
    port, Handler.out = int(sys.argv[1]), sys.argv[2]
    server = Server(('127.0.0.1', port), Handler)
    server.ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    server.ctx.load_cert_chain(sys.argv[3], sys.argv[4])
    if '--peer' in sys.argv[5:]:
        import call_peer
        peer = call_peer.Peer(Handler.out, say, lambda m: ROOM.pass_on(peer, m))
        ROOM.pages.append(peer)
    say('chat server up')
    server.serve_forever()


if __name__ == '__main__':
    main()
