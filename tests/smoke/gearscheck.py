#!/usr/bin/env python3
"""gearscheck.py - glxgears in a picture of the screen (W61-S05).

Usage: gearscheck.py <screen.ppm> <width> <height>

The screen must have that size, and a red, a green and a blue gear whose
middle, all three together, is where glxgears has it in a window as large as
that screen: a program that missed the new size draws elsewhere, or is cut off.
"""
import sys

from checkscreen import read_ppm

MIDDLE, NEAR = (0.43, 0.52), 0.04                   # of the screen's width and height


def main():
    path, want = sys.argv[1], (int(sys.argv[2]), int(sys.argv[3]))
    w, h, b = read_ppm(path)
    if (w, h) != want:
        raise SystemExit(f'gearscheck: FAIL {path} is {w}x{h}, not {want[0]}x{want[1]}')
    count, xs, ys = [0, 0, 0], [], []
    for y in range(24, h):                          # below dwm's bar
        for x in range(w):
            p = b[(y * w + x) * 3:(y * w + x) * 3 + 3]
            top = max(p)
            if top > 90 and sorted(p)[1] * 2 < top:
                count[p.index(top)] += 1
                xs.append(x)
                ys.append(y)
    if min(count) < w * h // 200:
        raise SystemExit(f'gearscheck: FAIL {path}: {count} red, green and blue pixels')
    mid = (min(xs) + max(xs)) / 2 / w, (min(ys) + max(ys)) / 2 / h
    ok = all(abs(m - at) < NEAR for m, at in zip(mid, MIDDLE)) and max(ys) - min(ys) > h // 2
    print(f'gearscheck: {"PASS" if ok else "FAIL"} {path} ({w}x{h}, {count} pixels, middle at {mid[0]:.2f}, {mid[1]:.2f})')
    sys.exit(not ok)


main()
