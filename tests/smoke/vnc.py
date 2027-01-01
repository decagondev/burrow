"""vnc.py - a few words of VNC for the smokes (W61-S03, S04): QEMU's server
on a Unix socket, without a password. shot() saves the screen as a PPM, also
when it is a texture of OpenGL's, which QEMU's screendump cannot read;
vncsize.py asks for another size. Protocol: RFC 6143.
"""
import socket
import struct

PIXELS = struct.pack('>BBBBHHHBBBxxx', 32, 24, 0, 1, 255, 255, 255, 0, 8, 16)   # R G B x
RAW, RICH_CURSOR, DESKTOP_SIZE = 0, -239, -223


def read(s, n):
    b = bytearray()
    while len(b) < n:
        part = s.recv(min(n - len(b), 1 << 20))
        if not part:
            raise SystemExit('vnc: the server closed the connection')
        b += part
    return bytes(b)


def connect(path):
    """The connected socket and the screen's width and height."""
    s = socket.socket(socket.AF_UNIX)
    s.settimeout(30)
    s.connect(path)
    s.sendall(read(s, 12))                          # its version is ours
    read(s, read(s, 1)[0])                          # the kinds of security
    s.sendall(b'\x01')                              # none
    if struct.unpack('>I', read(s, 4))[0]:
        raise SystemExit('vnc: refused')
    s.sendall(b'\x01')                              # others may stay
    w, h, _, n = struct.unpack('>HH16sI', read(s, 24))
    read(s, n)
    return s, w, h


def encodings(s, *which):
    s.sendall(struct.pack(f'>BxH{len(which)}i', 2, len(which), *which))


def shot(path, out):
    """The screen as it is now, into the PPM out."""
    s, w, h = connect(path)
    s.sendall(b'\x00\x00\x00\x00' + PIXELS)
    encodings(s, RAW)
    s.sendall(struct.pack('>BBHHHH', 3, 0, 0, 0, w, h))
    rows = [bytearray(w * 3) for _ in range(h)]
    left = w * h
    while left > 0:
        if read(s, 1) != b'\x00':
            raise SystemExit('vnc: an answer that is no picture')
        for _ in range(struct.unpack('>xH', read(s, 3))[0]):
            x, y, rw, rh, kind = struct.unpack('>HHHHi', read(s, 12))
            if kind != RAW:
                raise SystemExit(f'vnc: encoding {kind}')
            px = read(s, rw * rh * 4)
            for i in range(rh):
                row = px[i * rw * 4:(i + 1) * rw * 4]
                for c in range(3):
                    rows[y + i][x * 3 + c:(x + rw) * 3:3] = row[c::4]
            left -= rw * rh
    s.close()
    with open(out, 'wb') as f:
        f.write(b'P6\n%d %d\n255\n' % (w, h) + b''.join(rows))


def cursor(path, out):
    """The pointer's own picture, into the PPM out, black where it is clear;
    an error when the card shows none (the screen has it drawn in)."""
    s, w, h = connect(path)
    s.sendall(b'\x00\x00\x00\x00' + PIXELS)
    encodings(s, RAW, RICH_CURSOR)
    s.sendall(struct.pack('>BBHHHH', 3, 0, 0, 0, w, h))
    for _ in range(50):
        if read(s, 1) != b'\x00':
            raise SystemExit('vnc: an answer that is no picture')
        for _ in range(struct.unpack('>xH', read(s, 3))[0]):
            _, _, rw, rh, kind = struct.unpack('>HHHHi', read(s, 12))
            px = read(s, rw * rh * 4)
            if kind != RICH_CURSOR:
                continue
            mask, stride = read(s, (rw + 7) // 8 * rh), (rw + 7) // 8
            with open(out, 'wb') as f:
                f.write(b'P6\n%d %d\n255\n' % (rw, rh))
                for i in range(rw * rh):
                    seen = mask[i // rw * stride + i % rw // 8] >> (7 - i % rw % 8) & 1
                    f.write(px[i * 4:i * 4 + 3] if seen else b'\0\0\0')
            return sum(bin(b).count('1') for b in mask)
        s.sendall(struct.pack('>BBHHHH', 3, 1, 0, 0, w, h))
    raise SystemExit('vnc: the card shows no pointer of its own')
