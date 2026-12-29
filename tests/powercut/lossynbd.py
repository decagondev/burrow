#!/usr/bin/env python3
"""lossynbd.py - a disk that loses what it was not told to keep (W57-S06),
for tests/powercut/powercut.py: an NBD server on a Unix socket over an image
file. A write is seen by every later read, and lies in the image only once
the guest has flushed. SIGUSR1 is the power cut: within the next writes and
flushes, at one of them, the disk dies unanswered (a moment picked by the
clock would nearly always find it idle, and never a commit half written), and
a part of what waited reaches the image: every sector or not, whole writes
or not, or all up to some point; the superblock's two sectors go together,
as nothing can mend half of one (WAVE-57-ext4.md, S05). QEMU killed over an
image file would lose nothing the guest had sent: the host still has it.

  lossynbd.py <socket> <image> <seed>

Without the signal a guest that is gone is the cut. Prints "ready", then at the end how many writes waited and were kept. Serves
one connection. Only what QEMU asks for: fixed newstyle, simple replies.
"""
import os
import random
import signal
import socket
import struct
import sys

SECTOR = 512
SUPER = 2  # the superblock's first sector; the volume is the whole disk
MAGIC, OPTION, REPLY = 0x4E42444D41474943, 0x49484156454F5054, 0x3E889045565A9
REQUEST, ANSWER = 0x25609513, 0x67446698
OPT_EXPORT_NAME, OPT_ABORT, OPT_GO = 1, 2, 7
REP_ACK, REP_INFO, REP_UNSUP = 1, 3, 0x80000001
FLAGS = 1 | 4  # has flags, takes FLUSH
READ, WRITE, DISC, FLUSH = 0, 1, 2, 3
EINVAL = 22
SOON = 40  # a cut comes within so many writes and flushes: several commits'


class Gone(Exception):
    pass


def take(s, n):
    b = bytearray()
    while len(b) < n:
        try:
            more = s.recv(n - len(b))
        except ConnectionError:
            more = b''
        if not more:
            raise Gone
        b += more
    return bytes(b)


def greet(s, size):
    s.sendall(struct.pack('>QQH', MAGIC, OPTION, 1))  # fixed newstyle
    take(s, 4)
    while True:
        _, opt, n = struct.unpack('>QII', take(s, 16))
        take(s, n)

        def reply(kind, data=b''):
            s.sendall(struct.pack('>QIII', REPLY, opt, kind, len(data)) + data)
        if opt == OPT_EXPORT_NAME:
            s.sendall(struct.pack('>QH', size, FLAGS) + bytes(124))
            return
        if opt == OPT_GO:
            reply(REP_INFO, struct.pack('>HQH', 0, size, FLAGS))
            reply(REP_ACK)
            return
        reply(REP_ACK if opt == OPT_ABORT else REP_UNSUP)


class Fuse:
    """Counts writes and flushes down to the cut, once it is lit."""

    def __init__(self, r):
        self.left = None
        signal.signal(signal.SIGUSR1, lambda *_: setattr(self, 'left', r.randrange(SOON)))

    def burn(self):
        if self.left == 0:
            raise Gone
        if self.left is not None:
            self.left -= 1


def serve(s, image, waiting, fuse):
    """Until the guest says goodbye (True) or is gone (False)."""
    size = os.fstat(image).st_size
    greet(s, size)
    while True:
        magic, _, cmd, handle, at, n = struct.unpack('>IHHQQI', take(s, 28))
        assert magic == REQUEST, hex(magic)
        data, err = b'', 0
        if cmd in (WRITE, FLUSH):
            fuse.burn()
        if cmd == DISC:
            return True
        if cmd in (READ, WRITE) and at + n > size:
            err = EINVAL
        if cmd == WRITE:
            body = take(s, n)
            if not err:
                waiting.append((at, body))
        elif cmd == READ and not err:
            data = overlay(os.pread(image, n, at), at, waiting)
        elif cmd == FLUSH:
            for w_at, body in waiting:
                os.pwrite(image, body, w_at)
            waiting.clear()
        elif not err:
            err = EINVAL
        s.sendall(struct.pack('>IIQ', ANSWER, err, handle) + (b'' if err else data))


def overlay(b, at, waiting):
    out = bytearray(b)
    for w_at, body in waiting:
        lo, hi = max(at, w_at), min(at + len(b), w_at + len(body))
        if lo < hi:
            out[lo - at:hi - at] = body[lo - w_at:hi - w_at]
    return bytes(out)


def cut(image, waiting, r):
    """The power goes: what the medium got of the writes that waited."""
    kind, up_to, kept = r.choice(('sectors', 'writes', 'up to')), r.randrange(len(waiting) + 1), 0
    for n, (at, body) in enumerate(waiting):
        if kind == 'up to' and n >= up_to or kind == 'writes' and r.random() < 0.5:
            continue
        kept += 1
        if kind != 'sectors':
            os.pwrite(image, body, at)
            continue
        half = r.random() < 0.5
        for off in range(0, len(body), SECTOR):
            in_super = (at + off) // SECTOR in (SUPER, SUPER + 1)
            if half if in_super else r.random() < 0.5:
                os.pwrite(image, body[off:off + SECTOR], at + off)
    print(f'{len(waiting)} writes waited, {kept} kept at least in part ({kind})', flush=True)


def main():
    path, name, seed = sys.argv[1:]
    image = os.open(name, os.O_RDWR)
    listener = socket.socket(socket.AF_UNIX)
    listener.bind(path)
    listener.listen(1)
    fuse = Fuse(random.Random(int(seed) + 1))
    print('ready', flush=True)
    s, _ = listener.accept()
    waiting, r = [], random.Random(int(seed))
    try:
        clean = serve(s, image, waiting, fuse)
    except Gone:
        clean = False
    if clean and not waiting:
        print('closed, nothing waited', flush=True)
    else:
        cut(image, waiting, r)
    os.fsync(image)
    os.unlink(path)


main()
