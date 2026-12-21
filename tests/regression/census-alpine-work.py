#!/usr/bin/env python3
"""census-alpine-work.py - W53-S01: the files the Alpine census's W53 steps
open (tests/regression/census-alpine-run.sh), written into one directory:

  doc.pdf      a one-page PDF with a line of text, made by hand (no tools)
  letter.html  a short letter LibreOffice converts to .docx and PDF
  sheet.csv    two numbers and a formula cell, for Calc and Gnumeric
  drawing.svg  a red square on a blue ground, for Inkscape
  Maildir/     one message, for neomutt
  feed.xml     an RSS feed with two items, for newsboat (urls points at it)
  event.ics    one appointment, for calcurse
  mail.txt     a message for msmtp

Never writes outside the directory it is given.
Usage: census-alpine-work.py <dir>
Docs: docs/04-plan/waves/WAVE-53-alpine-programs.md (S01).
"""
import os
import sys


def pdf(text):
    """A one-page PDF (Helvetica, one line) with a correct xref table."""
    stream = f'BT /F1 24 Tf 72 700 Td ({text}) Tj ET'.encode()
    objs = [b'<< /Type /Catalog /Pages 2 0 R >>',
            b'<< /Type /Pages /Kids [3 0 R] /Count 1 >>',
            b'<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R '
            b'/Resources << /Font << /F1 5 0 R >> >> >>',
            b'<< /Length %d >>\nstream\n' % len(stream) + stream + b'\nendstream',
            b'<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>']
    out, offsets = bytearray(b'%PDF-1.4\n'), []
    for i, body in enumerate(objs, 1):
        offsets.append(len(out))
        out += b'%d 0 obj\n' % i + body + b'\nendobj\n'
    xref = len(out)
    out += b'xref\n0 %d\n0000000000 65535 f \n' % (len(objs) + 1)
    out += b''.join(b'%010d 00000 n \n' % o for o in offsets)
    out += b'trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n' % (len(objs) + 1, xref)
    return bytes(out)


FILES = {
    'letter.html': '<html><body><h1>A letter from Burrow</h1><p>Written on Burrow, converted by LibreOffice.</p></body></html>\n',
    'sheet.csv': 'item,amount\nfirst,20\nsecond,22\ntotal,=B2+B3\n',
    'drawing.svg': ('<svg xmlns="http://www.w3.org/2000/svg" width="200" height="200">'
                    '<rect width="200" height="200" fill="#2040c0"/>'
                    '<rect x="50" y="50" width="100" height="100" fill="#d02020"/></svg>\n'),
    'Maildir/cur/1.burrow:2,': ('From: Alice <alice@example.org>\nTo: burrow@example.org\n'
                                'Subject: hello from the census\nDate: Mon, 21 Dec 2026 10:00:00 +0000\n'
                                'Message-ID: <1@example.org>\n\nA message for neomutt.\n'),
    'feed.xml': ('<?xml version="1.0"?><rss version="2.0"><channel><title>Burrow news</title>'
                 '<link>http://example.org/</link><description>test</description>'
                 '<item><title>First item</title><link>http://example.org/1</link></item>'
                 '<item><title>Second item</title><link>http://example.org/2</link></item>'
                 '</channel></rss>\n'),
    'urls': '"exec:cat /work/feed.xml"\n',
    'event.ics': ('BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:-//burrow//census//EN\nBEGIN:VEVENT\n'
                  'UID:1@burrow\nDTSTAMP:20261221T100000Z\nDTSTART:20261224T090000Z\n'
                  'DTEND:20261224T100000Z\nSUMMARY:Burrow census meeting\nEND:VEVENT\nEND:VCALENDAR\n'),
    'mail.txt': 'From: burrow@example.org\nTo: alice@example.org\nSubject: census\n\nSent by msmtp.\n',
}


def main():
    d = sys.argv[1]
    for name, text in FILES.items():
        path = os.path.join(d, name)
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, 'w', newline='\n') as f:
            f.write(text)
    for sub in ('new', 'tmp'):
        os.makedirs(os.path.join(d, 'Maildir', sub), exist_ok=True)
    with open(os.path.join(d, 'doc.pdf'), 'wb') as f:
        f.write(pdf('A page from Burrow'))


if __name__ == '__main__':
    main()
