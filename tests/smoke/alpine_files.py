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
  office letter.docx a title, a paragraph shaded #d02020 and a line of
                   text, as minimal OOXML (W53-S03)
        sheet.xlsx item/amount rows 20 and 22 and total =B2+B3 with no
                   cached value, so a program must compute 42
  media photo.png  320x240 of #d02020, which GIMP exports as JPEG (W53-S06)
        drawing.svg 200x200 of #2040c0 with a #d02020 square at 50..150,
                   which Inkscape exports as PNG and shows
  mail  mail1..3.eml three mails, the last an HTML one on #d02020, and
        inbox.mbox the same as Thunderbird keeps them; feed.xml, two items;
        event.ics  a lunch on 24 December 2026 (W53-S07)

Never writes outside the directory it is given.
Usage: alpine_files.py <part> <dir>
Docs: docs/04-plan/waves/WAVE-53-alpine-programs.md (S02, S03, S06, S07).
"""
import io
import os
import struct
import sys
import zipfile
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


CT = 'http://schemas.openxmlformats.org/package/2006/content-types'
RELS = 'http://schemas.openxmlformats.org/package/2006/relationships'
OFFDOC = 'http://schemas.openxmlformats.org/officeDocument/2006/relationships'
SHADE = 'D02020'


def ooxml(main_part, main_type, parts):
    """A zip with the content types, the package's relationship to
    main_part, and parts ({name: xml})."""
    over = ''.join('<Override PartName="/%s" ContentType="%s"/>' % (n, t) for n, (t, _) in parts.items())
    files = {
        '[Content_Types].xml': '<Types xmlns="%s"><Default Extension="rels" ContentType="application/'
                               'vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" '
                               'ContentType="application/xml"/>%s</Types>' % (CT, over),
        '_rels/.rels': '<Relationships xmlns="%s"><Relationship Id="rId1" Type="%s/%s" Target="%s"/>'
                       '</Relationships>' % (RELS, OFFDOC, main_type, main_part)}
    files.update({n: x for n, (_, x) in parts.items()})
    out = io.BytesIO()
    with zipfile.ZipFile(out, 'w', zipfile.ZIP_DEFLATED) as z:
        for name, xml in files.items():
            z.writestr(name, '<?xml version="1.0" encoding="UTF-8" standalone="yes"?>' + xml)
    return out.getvalue()


def docx():
    w = 'http://schemas.openxmlformats.org/wordprocessingml/2006/main'
    body = ('<w:p><w:r><w:rPr><w:sz w:val="48"/></w:rPr><w:t>A letter from Burrow</w:t></w:r></w:p>'
            '<w:p><w:pPr><w:shd w:val="clear" w:color="auto" w:fill="%s"/><w:spacing w:before="240" '
            'w:after="240"/></w:pPr><w:r><w:rPr><w:sz w:val="96"/></w:rPr><w:t>shaded</w:t></w:r></w:p>'
            '<w:p><w:r><w:t>Written on Burrow, opened by LibreOffice.</w:t></w:r></w:p>') % SHADE
    doc = '<w:document xmlns:w="%s"><w:body>%s</w:body></w:document>' % (w, body)
    return ooxml('word/document.xml', 'officeDocument', {
        'word/document.xml': ('application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml', doc)})


def xlsx():
    m = 'http://schemas.openxmlformats.org/spreadsheetml/2006/main'
    def text(ref, t):
        return '<c r="%s" t="inlineStr"><is><t>%s</t></is></c>' % (ref, t)
    rows = [text('A1', 'item') + text('B1', 'amount'),
            text('A2', 'first') + '<c r="B2"><v>20</v></c>',
            text('A3', 'second') + '<c r="B3"><v>22</v></c>',
            text('A4', 'total') + '<c r="B4"><f>B2+B3</f></c>']
    sheet = '<worksheet xmlns="%s"><sheetData>%s</sheetData></worksheet>' % (
        m, ''.join('<row r="%d">%s</row>' % (i, r) for i, r in enumerate(rows, 1)))
    book = ('<workbook xmlns="%s" xmlns:r="%s"><sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/>'
            '</sheets></workbook>' % (m, OFFDOC))
    book_rels = ('<Relationships xmlns="%s"><Relationship Id="rId1" Type="%s/worksheet" '
                 'Target="worksheets/sheet1.xml"/></Relationships>' % (RELS, OFFDOC))
    return ooxml('xl/workbook.xml', 'officeDocument', {
        'xl/workbook.xml': ('application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml', book),
        'xl/_rels/workbook.xml.rels': ('application/vnd.openxmlformats-package.relationships+xml', book_rels),
        'xl/worksheets/sheet1.xml': ('application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml', sheet)})


def office():
    return {'letter.docx': docx(), 'sheet.xlsx': xlsx()}


PHOTO = (0xd0, 0x20, 0x20)


def media():
    svg = ('<svg xmlns="http://www.w3.org/2000/svg" width="200" height="200">'
           '<rect width="200" height="200" fill="#2040c0"/>'
           '<rect x="50" y="50" width="100" height="100" fill="#d02020"/></svg>\n')
    return {'photo.png': png(320, 240, PHOTO), 'drawing.svg': svg.encode()}


MAILS = [  # (from, subject, date, content type, body): S07's, oldest first
    ('Alice <alice@example.org>', 'Lunch on Thursday', 'Mon, 21 Dec 2026 09:00:00 +0000', 'text/plain',
     'Shall we have lunch on Thursday?\n'),
    ('Carol <carol@example.org>', 'Backups finished', 'Mon, 21 Dec 2026 12:00:00 +0000', 'text/plain',
     'Every backup finished.\n'),
    ('Bob <bob@example.org>', 'A red message', 'Tue, 22 Dec 2026 10:00:00 +0000', 'text/html',
     '<html><body style="background:#d02020;height:2000px"><p style="color:#ffffff">Red from Bob</p></body></html>\n'),
]


def mail_files():
    """S07's mails, one file each and as Thunderbird's mbox; a feed; a day's appointment."""
    out, mbox = {}, ''
    for i, (sender, subject, date, kind, body) in enumerate(MAILS, 1):
        mail = (f'From: {sender}\nTo: Burrow <burrow@example.org>\nSubject: {subject}\nDate: {date}\n'
                f'Message-ID: <{i}@example.org>\nMIME-Version: 1.0\nContent-Type: {kind}; charset=utf-8\n\n{body}')
        out[f'mail{i}.eml'] = mail.encode()
        mbox += f'From - Tue Dec 22 10:00:00 2026\n{mail}\n'
    out['inbox.mbox'] = mbox.encode()
    items = ''.join(f'<item><title>{t}</title><link>http://example.org/{i}</link><guid>{i}</guid>'
                    f'<pubDate>Tue, 22 Dec 2026 0{i}:00:00 GMT</pubDate><description>{t}.</description></item>'
                    for i, t in enumerate(('Burrow reads mail', 'Burrow reads the news'), 1))
    out['feed.xml'] = ('<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>Burrow news</title>'
                       f'<link>http://example.org/</link><description>News.</description>{items}</channel></rss>\n').encode()
    out['event.ics'] = '\r\n'.join((
        'BEGIN:VCALENDAR', 'VERSION:2.0', 'PRODID:-//Burrow//test//EN', 'BEGIN:VEVENT', 'UID:1@example.org',
        'DTSTAMP:20261222T090000Z', 'DTSTART:20261224T123000', 'DTEND:20261224T133000',
        'SUMMARY:Lunch with Alice', 'END:VEVENT', 'END:VCALENDAR', '')).encode()
    return out


PARTS = {'docs': docs, 'office': office, 'media': media, 'mail': mail_files}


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
