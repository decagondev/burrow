#!/usr/bin/env python3
"""alpine_files.py - the files a W53 part of tests/smoke/alpine.sh puts in
burrow's home, made with the standard library alone, in colours a check
can predict:

  docs  doc.pdf    two US-letter pages, each white with one block of
                   colour (page 1 red, page 2 blue) across x 72..540 and
                   y 72..400 from the top, and a line of black text below
        wall.png   1024x768 of #2e8b57, feh's wallpaper
        pic1..4.png 320x240 each of red, green, blue and yellow, nsxiv's
                   thumbnails

Never writes outside the directory it is given.
Usage: alpine_files.py <part> <dir>
Docs: docs/04-plan/waves/WAVE-53-alpine-programs.md (S02).
"""
import os
import struct
import sys
import zlib

PAGE_W, PAGE_H = 612, 792  # US letter in points
BLOCK = (72, 72, 540, 400)  # x0, y0 from the top, x1, y1
PAGE_COLOURS = ((1, 0, 0), (0, 0, 1))
WALL = (0x2e, 0x8b, 0x57)
PICS = ((255, 0, 0), (0, 255, 0), (0, 0, 255), (255, 255, 0))


def png(w, h, rgb):
    """A w x h truecolour PNG of one colour."""
    def chunk(kind, data):
        return struct.pack('>I', len(data)) + kind + data + struct.pack('>I', zlib.crc32(kind + data))
    row = b'\0' + bytes(rgb) * w
    return (b'\x89PNG\r\n\x1a\n' + chunk(b'IHDR', struct.pack('>IIBBBBB', w, h, 8, 2, 0, 0, 0)) +
            chunk(b'IDAT', zlib.compress(row * h)) + chunk(b'IEND', b''))


def page_stream(n, rgb):
    x0, y0, x1, y1 = BLOCK
    fill = '%g %g %g rg %d %d %d %d re f' % (*rgb, x0, PAGE_H - y1, x1 - x0, y1 - y0)
    text = 'BT 0 0 0 rg /F1 24 Tf 72 %d Td (Page %d from Burrow) Tj ET' % (PAGE_H - y1 - 60, n)
    return (fill + '\n' + text).encode()


def pdf(colours):
    """A PDF with a page per colour (page_stream's), with a correct xref table."""
    count = len(colours)
    kids = ' '.join('%d 0 R' % (4 + 2 * i) for i in range(count))
    objs = [b'<< /Type /Catalog /Pages 2 0 R >>',
            b'<< /Type /Pages /Kids [%s] /Count %d >>' % (kids.encode(), count),
            b'<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>']
    for i, rgb in enumerate(colours):
        stream = page_stream(i + 1, rgb)
        objs.append(b'<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %d %d] /Contents %d 0 R '
                    b'/Resources << /Font << /F1 3 0 R >> >> >>' % (PAGE_W, PAGE_H, 5 + 2 * i))
        objs.append(b'<< /Length %d >>\nstream\n' % len(stream) + stream + b'\nendstream')
    out, offsets = bytearray(b'%PDF-1.4\n'), []
    for i, body in enumerate(objs, 1):
        offsets.append(len(out))
        out += b'%d 0 obj\n' % i + body + b'\nendobj\n'
    xref = len(out)
    out += b'xref\n0 %d\n0000000000 65535 f \n' % (len(objs) + 1)
    out += b''.join(b'%010d 00000 n \n' % o for o in offsets)
    out += b'trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n' % (len(objs) + 1, xref)
    return bytes(out)


def docs():
    files = {'doc.pdf': pdf(PAGE_COLOURS), 'wall.png': png(1024, 768, WALL)}
    for i, rgb in enumerate(PICS, 1):
        files['pic%d.png' % i] = png(320, 240, rgb)
    return files


PARTS = {'docs': docs}


def main():
    if len(sys.argv) != 3 or sys.argv[1] not in PARTS:
        print('usage: alpine_files.py <%s> <dir>' % '|'.join(PARTS))
        return 2
    for name, data in PARTS[sys.argv[1]]().items():
        with open(os.path.join(sys.argv[2], name), 'wb') as f:
            f.write(data)
    return 0


if __name__ == '__main__':
    sys.exit(main())
