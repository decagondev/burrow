#!/usr/bin/env python3
"""vncsize.py - ask a VNC server for another window size (W61-S03).

Usage: vncsize.py <unix-socket> <width> <height> [<log> <text>]

With a log it waits (60 s) until the text is in it first. QEMU passes the
size on to the virtio GPU, as its own window does when it is dragged.
Protocol: vnc.py's, and SetDesktopSize from the community's RFB
specification. Never reads a picture.
"""
import struct
import sys
import time

import vnc

EXTENDED_DESKTOP_SIZE, SET_DESKTOP_SIZE = -308, 251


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
    s, _, _ = vnc.connect(path)
    vnc.encodings(s, EXTENDED_DESKTOP_SIZE)
    s.sendall(struct.pack('>BxHHBxIHHHHI', SET_DESKTOP_SIZE, w, h, 1, 0, 0, 0, w, h, 0))
    print(f'vncsize: asked for {w}x{h}')
    time.sleep(20)                                  # the size goes with the viewer


main()
