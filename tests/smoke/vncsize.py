#!/usr/bin/env python3
"""vncsize.py - ask a VNC server for another window size (W61-S03).

Usage: vncsize.py <unix-socket> <width> <height> [<log> <text>]

With a log it waits (60 s) until the text is in it first. QEMU passes the
size on to the virtio GPU, as its own window does when it is dragged.
Protocol: RFC 6143 without a password, and SetDesktopSize from the
community's RFB specification. Never reads a picture.
"""
import socket
import struct
import sys
import time

EXTENDED_DESKTOP_SIZE, SET_DESKTOP_SIZE = -308, 251


def read(s, n):
    b = b''
    while len(b) < n:
        part = s.recv(n - len(b))
        if not part:
            raise SystemExit('vncsize: the server closed the connection')
        b += part
    return b


def wait_for(log, text):
    for _ in range(600):
        try:
            with open(log, 'rb') as f:
                if text.encode() in f.read():
                    return
        except FileNotFoundError:
            pass
        time.sleep(0.1)
    raise SystemExit(f'vncsize: no "{text}" in {log}')


def main():
    path, w, h = sys.argv[1], int(sys.argv[2]), int(sys.argv[3])
    if len(sys.argv) > 5:
        wait_for(sys.argv[4], sys.argv[5])
    s = socket.socket(socket.AF_UNIX)
    s.settimeout(30)
    s.connect(path)
    s.sendall(read(s, 12))                          # its version is ours
    read(s, read(s, 1)[0])                          # the kinds of security
    s.sendall(b'\x01')                              # none
    if struct.unpack('>I', read(s, 4))[0]:
        raise SystemExit('vncsize: refused')
    s.sendall(b'\x01')                              # others may stay
    _, _, _, n = struct.unpack('>HH16sI', read(s, 24))
    read(s, n)
    s.sendall(struct.pack('>BxHi', 2, 1, EXTENDED_DESKTOP_SIZE))
    s.sendall(struct.pack('>BxHHBxIHHHHI', SET_DESKTOP_SIZE, w, h, 1, 0, 0, 0, w, h, 0))
    print(f'vncsize: asked for {w}x{h}')
    time.sleep(20)                                  # the size goes with the viewer


main()
