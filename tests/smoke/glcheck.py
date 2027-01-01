#!/usr/bin/env python3
"""glcheck.py - two screendumps of one scene by two renderers (W61-S04).

Usage: glcheck.py <a.ppm> <b.ppm>

They must be of one size, on average less than one step of 255 apart, and
fewer than 2 % of the values far apart (an edge may fall a pixel aside);
and the scene must be there: a few hundred colours, not one.
"""
import sys

from checkscreen import read_ppm


def main():
    (w, h, a), (w2, h2, b) = read_ppm(sys.argv[1]), read_ppm(sys.argv[2])
    if (w, h) != (w2, h2):
        raise SystemExit(f'glcheck: FAIL {w}x{h} and {w2}x{h2}')
    apart = [abs(p - q) for p, q in zip(a, b)]
    mean, far = sum(apart) / len(apart), 100 * sum(d > 24 for d in apart) / len(apart)
    colours = len({a[i:i + 3] for i in range(0, len(a), 3)})
    ok = mean < 1 and far < 2 and colours > 200
    print(f'glcheck: {"PASS" if ok else "FAIL"} ({w}x{h}, {colours} colours, {mean:.2f} apart on average, {far:.2f} % far)')
    sys.exit(not ok)


main()
