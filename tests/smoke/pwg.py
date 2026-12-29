#!/usr/bin/env python3
"""pwg.py - PWG raster (what a driverless printer is sent) as pages of
pixels, for make print-smoke (W56-S07), and as PNGs to look at:
`pwg.py <file> <out-prefix>`. Reads 8-bit gray and RGB only. The format is
PWG 5102.4: a sync word, then a page's 1796-byte header and its lines,
packed. Docs: docs/04-plan/waves/WAVE-56-everyday-pieces.md (S07)."""
import struct
import sys
import zlib

HEADER = 1796


class Page:
    def __init__(self, h, rows):
        be = lambda at: struct.unpack(">I", h[at:at + 4])[0]
        self.duplex, self.dpi, self.tumble = be(272), (be(276), be(280)), be(368)
        self.width, self.height = be(372), be(376)
        self.depth, self.line = be(388) // 8, be(392)
        # cupsInteger[1], [2]: how a back side was turned
        self.transform = struct.unpack(">ii", h[456:464])
        self.rows = rows

    def at(self, x_pt, y_pt):
        """The pixel at a place in points from the top left, as (r, g, b)."""
        x, y = int(x_pt * self.dpi[0] / 72), int(y_pt * self.dpi[1] / 72)
        p = self.rows[y][x * self.depth:(x + 1) * self.depth]
        return tuple(p) if self.depth == 3 else (p[0],) * 3

    def png(self, path):
        kind = 2 if self.depth == 3 else 0
        chunk = lambda t, d: struct.pack(">I", len(d)) + t + d + struct.pack(">I", zlib.crc32(t + d))
        with open(path, "wb") as f:
            f.write(b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", self.width, self.height, 8, kind, 0, 0, 0)) +
                    chunk(b"IDAT", zlib.compress(b"".join(b"\0" + bytes(r) for r in self.rows), 1)) + chunk(b"IEND", b""))


def pages(data):
    assert data[:4] == b"RaS2", "not PWG raster: %r" % data[:4]
    at, out = 4, []
    while at < len(data):
        h = data[at:at + HEADER]
        at += HEADER
        width, height, bits, line = (struct.unpack(">I", h[o:o + 4])[0] for o in (372, 376, 388, 392))
        assert bits in (8, 24), "%d bits a pixel" % bits
        depth, rows = bits // 8, []
        while len(rows) < height:
            times = data[at] + 1
            at += 1
            row = bytearray()
            while len(row) < line:
                n = data[at]
                at += 1
                if n < 128:  # one pixel n+1 times
                    row += data[at:at + depth] * (n + 1)
                    at += depth
                else:  # 257-n pixels as they are
                    row += data[at:at + depth * (257 - n)]
                    at += depth * (257 - n)
            rows += [bytes(row)] * times
        out.append(Page(h, rows))
    return out


if __name__ == "__main__":
    for i, p in enumerate(pages(open(sys.argv[1], "rb").read()), 1):
        p.png("%s-%d.png" % (sys.argv[2], i))
        print("page %d: %dx%d, %d dpi, %d bytes a pixel, duplex %d tumble %d, transform %s" %
              (i, p.width, p.height, p.dpi[0], p.depth, p.duplex, p.tumble, p.transform))
