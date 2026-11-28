#!/usr/bin/env python3
"""audit-collector.py - the other machine for auditshipd (W37-S05, make
audit-ship-smoke): an RFC 5425 syslog receiver over TLS on 127.0.0.1
<port> that takes RFC 5424 frames (a length, a space, the message), keeps
each audit line once by its mac in <out>/received.log (in the order it
first came), anchors in <out>/anchors.jsonl, and says what each
connection brought in <out>/collector.log. The first connection is cut
after <drop-after> audit lines (0: never), so the shipper must send again
what it lost. It also answers NTP on UDP <ntp-port> with the host's clock,
for busybox ntpd (PCI DSS 10.6). Never listens beyond loopback; stops on
SIGTERM.

Usage: audit-collector.py <port> <cert.pem> <key.pem> <out-dir> <drop-after> <ntp-port>
"""
import json
import os
import signal
import socket
import ssl
import struct
import sys
import threading
import time

port, cert, key, out, drop_after, ntp_port = sys.argv[1], sys.argv[2], sys.argv[3], sys.argv[4], int(sys.argv[5]), int(sys.argv[6])
lock = threading.Lock()
seen = set()
conns = 0
log = open(os.path.join(out, 'collector.log'), 'a', buffering=1)
received = open(os.path.join(out, 'received.log'), 'ab', buffering=0)
anchors = open(os.path.join(out, 'anchors.jsonl'), 'a', buffering=1)
NTP_DELTA = 2208988800  # 1900 to 1970


def say(msg):
    log.write(msg + '\n')


def read_exact(conn, n, buf):
    while len(buf) < n:
        b = conn.recv(65536)
        if not b:
            return None, buf
        buf += b
    return buf[:n], buf[n:]


def frames(conn):
    """Yields each message: a length in digits, a space, that many bytes."""
    buf = b''
    while True:
        while b' ' not in buf[:12]:
            b = conn.recv(65536)
            if not b:
                return
            buf += b
        n, _, buf = buf.partition(b' ')
        msg, buf = read_exact(conn, int(n), buf)
        if msg is None:
            return
        yield msg


def parse(msg):
    """<PRI>1 TIME HOST APP PROCID MSGID SD MSG: (msgid, msg)."""
    parts = msg.split(b' ', 7)
    if len(parts) != 8 or not parts[0].startswith(b'<') or not parts[0].endswith(b'>1'):
        raise ValueError('not an RFC 5424 message: %r' % msg[:60])
    return parts[5].decode(), parts[7]


def serve(conn, n):
    new = dup = lines = 0
    try:
        for msg in frames(conn):
            msgid, body = parse(msg)
            if msgid == 'audit':
                lines += 1
                mac = json.loads(body)['mac']
                with lock:
                    if mac in seen:
                        dup += 1
                    else:
                        seen.add(mac)
                        received.write(body + b'\n')
                        new += 1
                if n == 1 and drop_after and lines == drop_after:
                    say('conn %d: dropped after %d lines' % (n, lines))
                    conn.shutdown(socket.SHUT_RDWR)
                    break
            elif msgid == 'anchor':
                anchors.write(body.decode() + '\n')
                say('conn %d: anchor %s' % (n, body.decode()))
            else:
                say('conn %d: %s %s' % (n, msgid, body.decode()))
    except (OSError, ValueError, ssl.SSLError) as e:
        say('conn %d: %s' % (n, e))
    finally:
        conn.close()
        say('conn %d: %d new, %d again' % (n, new, dup))


def accept(srv, ctx):
    global conns
    while True:
        raw, _ = srv.accept()
        raw.settimeout(600)
        try:
            conn = ctx.wrap_socket(raw, server_side=True)
        except (OSError, ssl.SSLError) as e:
            say('handshake: %s' % e)
            raw.close()
            continue
        with lock:
            conns += 1
            n = conns
        say('conn %d: %s' % (n, conn.version()))
        threading.Thread(target=serve, args=(conn, n), daemon=True).start()


def ntp(sock):
    """A server's answer (mode 4, stratum 2) to every client request."""
    while True:
        req, addr = sock.recvfrom(512)
        if len(req) < 48:
            continue
        now = time.time() + NTP_DELTA
        ts = struct.pack('!II', int(now), int((now % 1) * 2**32))
        vn = (req[0] >> 3) & 7
        head = struct.pack('!BBbb', (vn << 3) | 4, 2, 6, -20) + struct.pack('!II', 0, 0x100) + b'LOCL'
        sock.sendto(head + ts + req[40:48] + ts + ts, addr)


ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
ctx.load_cert_chain(cert, key)
srv = socket.create_server(('127.0.0.1', int(port)))
udp = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
udp.bind(('127.0.0.1', ntp_port))
threading.Thread(target=ntp, args=(udp,), daemon=True).start()
threading.Thread(target=accept, args=(srv, ctx), daemon=True).start()
signal.signal(signal.SIGTERM, lambda *_: sys.exit(0))
say('listening on %s, ntp on %d' % (port, ntp_port))
while True:
    time.sleep(1)
