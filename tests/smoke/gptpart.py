#!/usr/bin/env python3
"""gptpart.py - copy one partition of a GPT disk image out by its name
(W42-S07: make tether-demo-smoke checks the stick's root with e2fsck).

Reads the primary GPT header at LBA 1 and its entries, finds the entry
whose UTF-16 name is <name>, and writes its sectors to <out>, skipping
runs of zeros so the copy stays sparse. Never writes <image>. Exit 1 if
the image has no GPT or no such partition.

Usage: gptpart.py <image> <name> <out>
"""
import struct
import sys

SECTOR = 512
CHUNK = 1 << 20


def main():
    image, name, out = sys.argv[1:4]
    with open(image, "rb") as f:
        f.seek(SECTOR)
        hdr = f.read(92)
        if hdr[:8] != b"EFI PART":
            sys.exit("gptpart: %s has no GPT" % image)
        entries_lba, count, size = struct.unpack_from("<QII", hdr, 72)
        f.seek(entries_lba * SECTOR)
        table = f.read(count * size)
        for i in range(count):
            e = table[i * size:(i + 1) * size]
            first, last = struct.unpack_from("<QQ", e, 32)
            if first and e[56:128].decode("utf-16-le").rstrip("\0") == name:
                break
        else:
            sys.exit("gptpart: %s has no partition named %r" % (image, name))
        left = (last - first + 1) * SECTOR
        f.seek(first * SECTOR)
        with open(out, "wb") as o:
            o.truncate(left)
            while left:
                data = f.read(min(CHUNK, left))
                if data.strip(b"\0"):
                    o.write(data)
                else:
                    o.seek(len(data), 1)
                left -= len(data)


if __name__ == "__main__":
    main()
