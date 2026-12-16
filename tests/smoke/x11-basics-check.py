#!/usr/bin/env python3
"""x11-basics-check.py - the screenshots W50-S03's smoke took on Burrow
(tests/smoke/keys/x11-basics.keys), copied off the ext2 root by debugfs:
Print's whole screen (1024x768, dwm's bar #005577 at 400,10), Shift+Print's
region dragged from 100,100 to 299,199 (200x100) and xshot -w's focused st
(about the screen's width, below the bar). Each must be a valid 8-bit RGB PNG
whose rows decode. Reads only the files named; writes nothing.
Docs: docs/04-plan/waves/WAVE-50-everyday-basics.md (S03).

Usage: x11-basics-check.py <shots-dir>"""
import os
import struct
import sys
import zlib


def load(path):
    b = open(path, 'rb').read()
    if b[:8] != b'\x89PNG\r\n\x1a\n':
        raise SystemExit(f'X11 BASICS FAIL: {path} is not a PNG')
    pos, idat, w = 8, b'', None
    while pos < len(b):
        n, kind = struct.unpack('>I4s', b[pos:pos + 8])
        data = b[pos + 8:pos + 8 + n]
        if zlib.crc32(b[pos + 4:pos + 8 + n]) != struct.unpack('>I', b[pos + 8 + n:pos + 12 + n])[0]:
            raise SystemExit(f'X11 BASICS FAIL: {path}: bad CRC in {kind}')
        if kind == b'IHDR':
            w, h, depth, color = struct.unpack('>IIBB', data[:10])
            if (depth, color) != (8, 2):
                raise SystemExit(f'X11 BASICS FAIL: {path}: not 8-bit RGB')
        elif kind == b'IDAT':
            idat += data
        pos += 12 + n
    raw = zlib.decompress(idat)
    if len(raw) != (w * 3 + 1) * h:
        raise SystemExit(f'X11 BASICS FAIL: {path}: {len(raw)} bytes for {w}x{h}')
    return w, h, raw


def pixel(img, x, y):
    w, _, raw = img
    i = y * (w * 3 + 1) + 1 + x * 3
    return '#%02x%02x%02x' % tuple(raw[i:i + 3])


def main():
    d = sys.argv[1]
    names = sorted(os.listdir(d))
    if len(names) != 3 or 'win.png' not in names:
        raise SystemExit(f'X11 BASICS FAIL: shots are {names}')
    dated = [n for n in names if n != 'win.png']
    shots = {n: load(os.path.join(d, n)) for n in names}
    sizes = sorted((shots[n][0], shots[n][1]) for n in dated)
    if sizes != [(200, 100), (1024, 768)]:
        raise SystemExit(f'X11 BASICS FAIL: Print and Shift+Print gave {sizes}')
    full = next(shots[n] for n in dated if shots[n][0] == 1024)
    if pixel(full, 400, 10) != '#005577':
        raise SystemExit(f'X11 BASICS FAIL: the whole screen has {pixel(full, 400, 10)} at 400,10, not the bar')
    win = shots['win.png']
    if not 1000 <= win[0] <= 1024 or not 600 < win[1] < 768:  # st's cells and dwm's border: 1016x747
        raise SystemExit(f'X11 BASICS FAIL: xshot -w took {win[0]}x{win[1]}, not st below the bar')
    print(f'X11 BASICS SHOTS PASS (screen 1024x768, region 200x100, window {win[0]}x{win[1]})')


main()
