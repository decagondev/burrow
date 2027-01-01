#!/usr/bin/env python3
"""drmcheck.py - the pictures make drm-smoke saved (W61-S03).

Usage: drmcheck.py <folder> <width>x<height> [whole]

The size is the screen's while a program has it. With "whole" every picture
taken while drmtest flips is one colour from edge to edge: no half of the
last one (a copied framebuffer may be caught half way, a flipped one not).
Exit 1 with one line per failure.
"""
import os
import sys

from checkscreen import read_ppm

RED, BLUE, GREEN, GOLD = b'\xc0\x20\x20', b'\x20\x20\xc0', b'\x20\xa0\x40', b'\xe0\xb0\x20'
BAND = b'\x00\x7d\x9c'    # the console's top left corner
bad = []


def main():
    folder, size = sys.argv[1], tuple(int(v) for v in sys.argv[2].split('x'))
    whole = 'whole' in sys.argv[3:]
    seen = {}
    for name in sorted(os.listdir(folder)):
        if name.startswith('drm-') and name.endswith('.ppm'):
            seen[name[4:-4]] = read_ppm(os.path.join(folder, name))

    def same(name, colours, size=size):
        if name not in seen:
            return
        w, h, rgb = seen[name]
        if (w, h) != size:
            bad.append(f'{name}: {w}x{h}, want {size[0]}x{size[1]}')
        if not any(rgb == c * (w * h) for c in colours):
            bad.append(f'{name}: not one colour of {[c.hex() for c in colours]}: {rgb[:3].hex()} ... {rgb[-3:].hex()}')

    if whole:
        for i in range(1, 5):
            same(f'flip{i}', (RED, BLUE))
    same('share', (GOLD,))
    same('hold', (GREEN,))
    same('resize', (GOLD,))
    for name in ('console', 'back'):
        if name in seen and seen[name][2][:3] != BAND:
            bad.append(f'{name}: the text console is not back ({seen[name][2][:3].hex()})')
    if 'back' in seen and seen['back'][2] == seen['console'][2]:
        bad.append('back: what was typed since is not on the screen')
    for name, size2 in (('bars', (1024, 768)), ('atomic', (1280, 720))):
        if name in seen:
            w, h, rgb = seen[name]
            row = {rgb[(h // 4 * w + x) * 3:][:3] for x in range(w)}
            if (w, h) != size2 or len(row) != 7:
                bad.append(f'{name}: {w}x{h} with {len(row)} colours in a row, want {size2} and 7 bars')
    for line in bad:
        print(f'drmcheck: FAIL {line}')
    print(f'drmcheck: {len(seen)} pictures, {len(bad)} wrong')
    sys.exit(bool(bad))


main()
