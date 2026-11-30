#!/usr/bin/env python3
# isoextract.py - copies files out of an ISO 9660 image (W40-S08: AROS's
# m68k Live CD, whose system Amiberry mounts as a directory), with Rock
# Ridge names where the image has them, else the ISO names less ";1".
# Only reads the image; never writes outside <out-dir>, and refuses a name
# that would leave it. Standard library only: WSL has no ISO tools.
# Docs: docs/04-plan/waves/WAVE-40-sdl-emulators.md (S08).
#
# Usage: isoextract.py <image.iso> <out-dir> [-x path ...]
#        (everything but the paths after -x, each relative to the root)
import os
import sys

SECTOR = 2048


def rr_name(su):
    """The Rock Ridge NM entry's name in a system-use area, else None."""
    i, name = 0, b''
    while i + 4 <= len(su):
        sig, n = su[i:i + 2], su[i + 2]
        if n < 4:
            break
        if sig == b'NM':
            name += su[i + 5:i + n]
        i += n
    return name or None


def entries(f, lba, size):
    """(name, is_dir, lba, size) for each record of a directory's extent."""
    f.seek(lba * SECTOR)
    data = f.read(size)
    pos = 0
    while pos < len(data):
        n = data[pos]
        if n == 0:  # records never cross a sector: the rest of it is padding
            pos = (pos // SECTOR + 1) * SECTOR
            continue
        rec = data[pos:pos + n]
        pos += n
        nl = rec[32]
        raw = rec[33:33 + nl]
        if raw in (b'\x00', b'\x01'):
            continue
        su = rec[33 + nl + (1 - nl % 2):]
        name = rr_name(su) or raw.split(b';')[0].rstrip(b'.')
        yield (name.decode('latin-1'), bool(rec[25] & 2),
               int.from_bytes(rec[2:6], 'little'), int.from_bytes(rec[10:14], 'little'))


def copy(f, lba, size, path):
    f.seek(lba * SECTOR)
    with open(path, 'wb') as out:
        while size:
            chunk = f.read(min(size, 1 << 20))
            out.write(chunk)
            size -= len(chunk)


def walk(f, lba, size, out, rel, skip):
    for name, is_dir, elba, esize in entries(f, lba, size):
        if name in ('.', '..') or '/' in name:
            raise SystemExit('isoextract: refusing the name %r' % name)
        if rel + name in skip:
            continue
        path = os.path.join(out, name)
        if is_dir:
            os.makedirs(path, exist_ok=True)
            walk(f, elba, esize, path, rel + name + '/', skip)
        else:
            copy(f, elba, esize, path)


def main():
    args = sys.argv[3:]
    if len(sys.argv) < 3 or any(a != '-x' for a in args[::2]) or len(args) % 2:
        raise SystemExit('usage: isoextract.py <image.iso> <out-dir> [-x path ...]')
    with open(sys.argv[1], 'rb') as f:
        f.seek(16 * SECTOR)
        pvd = f.read(SECTOR)
        if pvd[0] != 1 or pvd[1:6] != b'CD001':
            raise SystemExit('isoextract: %s has no primary volume descriptor' % sys.argv[1])
        root = pvd[156:190]
        os.makedirs(sys.argv[2], exist_ok=True)
        walk(f, int.from_bytes(root[2:6], 'little'), int.from_bytes(root[10:14], 'little'),
             sys.argv[2], '', set(args[1::2]))


if __name__ == '__main__':
    main()
