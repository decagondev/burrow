#!/usr/bin/env python3
"""rdp-host.py - the host's side of make rdp-smoke (W49-S02).

A TCP proxy in front of two FreeRDP shadow servers, each with a
certificate of its own: connections go to the first server until a GET of
/switch on the control port, then to the second, so the client on Burrow
sees the same host and port present a changed certificate. Every
connection and the switch are logged ("proxy: ..." lines) to stdout.

It never listens beyond 127.0.0.1 (QEMU's user network reaches it as
10.0.2.2) and never touches a file. Used by tests/smoke/rdp-smoke.sh.

Usage: rdp-host.py <listen-port> <first-port> <second-port> <control-port>
"""
import http.server
import re
import socket
import sys
import threading

listen_port, first, second, control = (int(a) for a in sys.argv[1:5])
xhello_log = sys.argv[5] if len(sys.argv) > 5 else None
target = [first]
lock = threading.Lock()


def log(text):
    print("proxy: " + text, flush=True)


def pump(src, dst):
    try:
        while True:
            data = src.recv(65536)
            if not data:
                break
            dst.sendall(data)
    except OSError:
        pass
    for s in (src, dst):
        try:
            s.shutdown(socket.SHUT_RDWR)
        except OSError:
            pass


def serve_proxy():
    lsock = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
    lsock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    lsock.bind(("127.0.0.1", listen_port))
    lsock.listen(8)
    while True:
        conn, _ = lsock.accept()
        with lock:
            port = target[0]
        log("connection to %s" % ("first" if port == first else "second"))
        try:
            up = socket.create_connection(("127.0.0.1", port))
        except OSError as e:
            log("server refused: %s" % e)
            conn.close()
            continue
        for a, b in ((conn, up), (up, conn)):
            threading.Thread(target=pump, args=(a, b), daemon=True).start()


class Control(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path == "/keys" and xhello_log:
            with open(xhello_log, errors="replace") as f:
                keys = "".join(re.findall(r"xhello: key (\w)\b", f.read()))
            body = (keys + "\n").encode()
        elif self.path == "/switch":
            with lock:
                target[0] = second
            log("switched to second")
            body = b"switched\n"
        else:
            self.send_error(404)
            return
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


threading.Thread(target=serve_proxy, daemon=True).start()
log("listening on %d" % listen_port)
http.server.HTTPServer(("127.0.0.1", control), Control).serve_forever()
