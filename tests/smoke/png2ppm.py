#!/usr/bin/env python3
"""png2ppm.py - a PNG a program on Burrow wrote, as a PPM that
tests/smoke/checkscreen.py can check (W52-S06: Firefox's headless
screenshot, copied off the root by tests/smoke/alpine.sh). Reads 8-bit
truecolour PNGs, with or without alpha, not interlaced (what Firefox and
most programs write); alpha is dropped. Anything else exits 1 with one line.
Needs only the standard library. Never writes anywhere but <out.ppm>.

Usage: png2ppm.py <in.png> <out.ppm>
Docs: docs/04-plan/waves/WAVE-52-alpine-containers.md (S06).
"""
import struct
import sys
import zlib

SIGNATURE = b'\x89PNG\r\n\x1a\n'
CHANNELS = {2: 3, 6: 4}  # colour type: truecolour, truecolour with alpha


def chunks(data):
    pos = len(SIGNATURE)
    while pos + 8 <= len(data):
        size, kind = struct.unpack('>I4s', data[pos:pos + 8])
        yield kind, data[pos + 8:pos + 8 + size]
        pos += 12 + size


def paeth(a, b, c):
    p = a + b - c
    pa, pb, pc = abs(p - a), abs(p - b), abs(p - c)
    if pa <= pb and pa <= pc:
        return a
    return b if pb <= pc else c


def unfilter(raw, width, height, bpp):
    """The image's rows with each row's filter undone (PNG spec, 9.2)."""
    stride, rows, prev, pos = width * bpp, [], bytearray(width * bpp), 0
    for _ in range(height):
        kind, row = raw[pos], bytearray(raw[pos + 1:pos + 1 + stride])
        pos += 1 + stride
        for i in range(stride):
            a = row[i - bpp] if i >= bpp else 0
            b, c = prev[i], prev[i - bpp] if i >= bpp else 0
            row[i] = (row[i] + (0, a, b, (a + b) // 2, paeth(a, b, c))[kind]) & 0xFF
        rows.append(row)
        prev = row
    return rows


def main():
    data = open(sys.argv[1], 'rb').read()
    if not data.startswith(SIGNATURE):
        sys.exit('png2ppm: %s is not a PNG' % sys.argv[1])
    idat, head = b'', None
    for kind, body in chunks(data):
        if kind == b'IHDR':
            head = struct.unpack('>IIBBBBB', body)
        elif kind == b'IDAT':
            idat += body
    width, height, depth, colour, _, _, interlace = head
    if depth != 8 or colour not in CHANNELS or interlace:
        sys.exit('png2ppm: depth %d, colour type %d, interlace %d not read' % (depth, colour, interlace))
    bpp = CHANNELS[colour]
    rows = unfilter(zlib.decompress(idat), width, height, bpp)
    out = bytearray(b'P6\n%d %d\n255\n' % (width, height))
    for row in rows:
        for x in range(width):
            out += row[x * bpp:x * bpp + 3]
    open(sys.argv[2], 'wb').write(out)


if __name__ == '__main__':
    main()
