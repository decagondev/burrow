#!/usr/bin/env python3
"""print-programs.py - the printer of make print-programs-smoke (W56-S08)
and the check of what the programs printed on it. `serve` runs one colour
printer that takes only raster until it is killed, so what it keeps are
pixels. `check` reads its documents in the order they came:

  gedit   blocks.txt, a bar of 20 full blocks and one of 10
  qtpad   ratio.txt, a bar of 20 and one of 5
  writer  letter.docx, a paragraph shaded #d02020
  zathura doc.pdf, page 1 with a red block and page 2 with a blue one

Usage: print-programs.py serve <build-dir> <port> <ipp-port> <work-dir>
       print-programs.py check <work-dir> [a prefix for the pages' PNGs]
Docs: docs/04-plan/waves/WAVE-56-everyday-pieces.md (S08)."""
import glob
import os
import signal
import sys

import pwg
from printers import Printer

DARK, GAP = 100, 6  # a bar's pixel; the widest seam between two block characters


def bars(page):
    """The widths of the page's solid bars, from the top: rows whose longest dark run is over 0.3 inch, grouped; a line thinner than 1/20 inch is a rule."""
    out, last = [], 0
    for row in page.rows[::4]:
        dark = [x for x in range(page.width) if row[x * page.depth] < DARK]
        best = start = 0
        for i, x in enumerate(dark):
            if i and x - dark[i - 1] > GAP:
                start = i
            best = max(best, x - dark[start] + 1)
        best = best if best > page.dpi[0] * 0.3 else 0
        if best and not last:
            out.append([best, 4])
        elif best:
            out[-1] = [max(out[-1][0], best), out[-1][1] + 4]
        last = best
    return [width for width, rows in out if rows > page.dpi[1] / 20]


def share(page, colour):
    """How much of the page is this colour, near enough, in per cent (every 8th pixel of every 8th row)."""
    seen = [row[x * page.depth:(x + 1) * page.depth] for row in page.rows[::8] for x in range(0, page.width, 8)]
    return 100 * sum(len(p) == 3 and all(abs(a - b) <= 12 for a, b in zip(p, colour)) for p in seen) / len(seen)


def ratio(want):
    def look(pages):
        b = bars(pages[0])
        return len(pages) == 1 and len(b) == 2 and abs(b[0] / b[1] - want) < want * 0.05, "bars %s on %d page(s)" % (b, len(pages))
    return look


def shaded(pages):
    s = share(pages[0], (0xD0, 0x20, 0x20))
    return len(pages) == 1 and 1 < s < 20, "%.1f%% of page 1 of %d is #d02020" % (s, len(pages))


def blocks(pages):
    # 468 x 328 points of 612 x 792: 31.7 per cent
    s = [share(p, c) for p, c in zip(pages, ((255, 0, 0), (0, 0, 255)))]
    return len(pages) == 2 and all(29 < x < 33 for x in s), "red and blue %s%% of %d pages" % (["%.1f" % x for x in s], len(pages))


WANT = (("gedit", ratio(2)), ("qtpad", ratio(4)), ("writer", shaded), ("zathura", blocks))


def check(work, prefix):
    kept = sorted((f for f in glob.glob(work + "/office/*") if os.path.isfile(f)), key=os.path.getmtime)
    failed = len(kept) != len(WANT)
    print("print-programs: the printer kept %s" % [os.path.basename(f) for f in kept])
    for (name, look), f in zip(WANT, kept):
        pages = pwg.pages(open(f, "rb").read())
        for i, p in enumerate(pages, 1):
            p.png("%s%s-%d.png" % (prefix, name, i))
        good, seen = look(pages)
        print("print-programs: %s %s (%s)" % (name, "ok" if good else "FAIL", seen))
        failed |= not good
    print("PRINT PROGRAMS %s" % ("FAIL" if failed else "PASS"))
    return int(failed)


def main():
    if sys.argv[1] == "check":
        return check(sys.argv[2], sys.argv[3] if len(sys.argv) > 3 else sys.argv[2] + "/")
    build, ports, work = os.path.abspath(sys.argv[2]), [int(p) for p in sys.argv[3:5]], sys.argv[5]
    os.makedirs(work, exist_ok=True)
    p = Printer(build, work, "office", ports, "image/pwg-raster", "-s", "10,10")  # a colour printer
    signal.signal(signal.SIGTERM, lambda *a: sys.exit(0))
    try:
        signal.pause()
    finally:
        p.off()


if __name__ == "__main__":
    sys.exit(main())
