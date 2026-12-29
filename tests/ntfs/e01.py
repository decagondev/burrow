#!/usr/bin/env python3
"""e01.py - unpacks a one-file EnCase disk image (E01) into a sparse raw one
(W56-S04): the volume Windows made that tests/regression/ntfs_interop.sh
reads is published in that form. Checks each stored chunk (zlib's own
checksum, or the Adler-32 behind a plain one). Never writes past the size
the image states.

Usage: tests/ntfs/e01.py <image.E01> <image.raw>
"""
import struct
import sys
import zlib

SECTION = 76  # type[16], next u64, size u64, padding, checksum
TABLE_HEADER = 24
COMPRESSED = 1 << 31


def main(source, target):
    data = open(source, 'rb').read()
    if data[:8] != b'EVF\x09\x0d\x0a\xff\x00':
        sys.exit(f'e01: {source} is not an E01 image')
    out = open(target, 'wb')
    at, number, sectors_end = 13, 0, 0
    chunk_bytes = size_bytes = 0
    while True:
        kind = data[at:at + 16].rstrip(b'\0').decode()
        following, size = struct.unpack_from('<QQ', data, at + 16)
        body = at + SECTION
        if kind in ('volume', 'disk') and not size_bytes:
            _, per_chunk, sector, count = struct.unpack_from('<IIIQ', data, body + 4)
            chunk_bytes, size_bytes = per_chunk * sector, count * sector
            out.truncate(size_bytes)
        elif kind == 'sectors':
            sectors_end = at + size
        elif kind == 'table':
            count, _, base = struct.unpack_from('<IIQ', data, body)
            entries = struct.unpack_from(f'<{count}I', data, body + TABLE_HEADER)
            starts = [base + (e & ~COMPRESSED) for e in entries]
            for i, entry in enumerate(entries):
                stored = data[starts[i]:starts[i + 1] if i + 1 < count else sectors_end]
                if entry & COMPRESSED:
                    chunk = zlib.decompressobj().decompress(stored)
                else:
                    want = min(chunk_bytes, size_bytes - number * chunk_bytes)
                    chunk, check = stored[:want], struct.unpack_from('<I', stored, want)[0]
                    if zlib.adler32(chunk) != check:
                        sys.exit(f'e01: chunk {number} is damaged')
                if chunk.strip(b'\0'):
                    out.seek(number * chunk_bytes)
                    out.write(chunk)
                number += 1
        elif kind == 'next':
            sys.exit('e01: the image has more files')
        if kind == 'done' or following <= at:
            break
        at = following
    if not size_bytes or number * chunk_bytes < size_bytes:
        sys.exit(f'e01: {number} chunks do not make {size_bytes} bytes')


if __name__ == '__main__':
    if len(sys.argv) != 3:
        sys.exit(__doc__)
    main(*sys.argv[1:])
