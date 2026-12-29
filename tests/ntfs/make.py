#!/usr/bin/env python3
"""make.py - fills NTFS volumes through Linux's drivers with what
kernel/fs/ntfs must read (W56-S04), and writes down each file's SHA-256 as
the driver reads it back. Runs as real root, on the host or in a VM, for
tests/regression/ntfs_interop.sh and tests/ntfs/fixture.sh.

  make.py <disk or image> <work-dir> <small|big>

On an empty volume it writes, with ntfs-3g: files inside their record and
outside it, long and 8.3 names, a directory of many names, a file in
hundreds of pieces (an attribute list), sparse files, compressed files, a
junction, WSL's link, and a file marked as compressed by "compact /exe".
Then, where the kernel has it, with ntfs3: symbolic links and a file whose
end was never written. "small" keeps it under a few megabytes. Leaves
<work>/sums and <work>/links, and <work>/made last; <work>/ntfs3 says that
driver took part.
"""
import hashlib
import os
import random
import struct
import subprocess
import sys
import tempfile

REPARSE = 'system.ntfs_reparse_data'
ATTRIB = 'system.ntfs_attrib'
DOS_NAME = 'system.ntfs_dos_name'
FILE_ATTRIBUTE_COMPRESSED = 0x800
JUNCTION, LX_SYMLINK, WOF = 0xA0000003, 0xA000001D, 0x80000017
CLUSTER = 4096


def write(name, data):
    with open(name, 'wb') as f:
        f.write(data)


def text(size):
    line = b'%d bottles of beer on the wall, and if one of them should happen to fall, one fewer\n'
    lines = b''.join(line % i for i in range(size // 80 + 1))
    return lines[:size]


def noise(size):
    return random.Random(size).randbytes(size)


def reparse(name, tag, data):
    os.setxattr(name, REPARSE, struct.pack('<IHH', tag, len(data), 0) + data)


def junction(name, target):
    os.mkdir(name)
    sub, shown = ('\\??\\' + target).encode('utf-16le'), target.encode('utf-16le')
    names = sub + b'\0\0' + shown + b'\0\0'
    reparse(name, JUNCTION, struct.pack('<HHHH', 0, len(sub), len(sub) + 2, len(shown)) + names)


def fragmented(count):
    """A file that grows a cluster at a time in turns with another one, with
    a hole after each: its runs do not fit into one record."""
    data = text(count * CLUSTER)
    with open('in pieces.txt', 'wb', buffering=0) as a, open('between', 'wb', buffering=0) as b:
        for i in range(count):
            piece = data[i * CLUSTER:(i + 1) * CLUSTER]
            a.seek(2 * i * CLUSTER)
            a.write(piece)
            b.write(piece)
    os.remove('between')


def compressed(scale):
    os.mkdir('compressed')
    os.setxattr('compressed', ATTRIB, struct.pack('<I', FILE_ATTRIBUTE_COMPRESSED))
    os.chdir('compressed')
    write('text.txt', text(200000 * scale))
    write('one unit.txt', text(65536))
    write('small.txt', text(9000))
    write('in the record.txt', b'tiny\n')
    # units kept as they are, holes, and compressed ones, in one file
    write('mixed.bin', text(65536) + noise(65536) + bytes(131072) + text(70000))
    with open('hole.bin', 'wb') as f:
        f.write(text(5000))
        f.seek(300000)
        f.write(text(5000))
    if not os.stat('text.txt').st_blocks * 512 < 100000 * scale:
        sys.exit('make.py: ntfs-3g compressed nothing')
    os.chdir('..')


def with_ntfs3g(names, pieces, scale):
    write('small.txt', b'small\n')
    write('empty', b'')
    write('big.txt', text(100000 * scale))
    write('Übergröße 日本 😀.txt', b'a name\n')
    write('a long name with a short one.txt', b'two names\n')
    os.setxattr('a long name with a short one.txt', DOS_NAME, b'ALONGN~1.TXT')
    write('read only.txt', b'look, do not touch\n')
    os.setxattr('read only.txt', ATTRIB, struct.pack('<I', 1))
    os.makedirs('dir/deeper/deepest')
    write('dir/deeper/deepest/file', b'down here\n')
    os.link('small.txt', 'dir/hard link')
    os.mkdir('many')
    for i in range(names):
        write(f'many/a file with a name of some length, number {i}', b'%d\n' % i)
    for i in range(0, names, 7):
        os.remove(f'many/a file with a name of some length, number {i}')
    with open('sparse.bin', 'wb') as f:
        f.truncate(3 << 20)
        f.seek(1 << 20)
        f.write(text(10000))
    fragmented(pieces)
    compressed(scale)
    junction('junction', 'C:\\Users\\Public')
    write('wsl link', b'')
    reparse('wsl link', LX_SYMLINK, struct.pack('<I', 2) + b'dir/deeper')
    write('program.exe', b'')
    reparse('program.exe', WOF, struct.pack('<IIII', 1, 2, 1, 0))


def with_ntfs3():
    os.symlink('dir/deeper', 'link to a directory')
    os.symlink('../small.txt', 'dir/link up')
    with open('unwritten.bin', 'wb') as f:
        f.write(text(5000))
        f.flush()
        os.posix_fallocate(f.fileno(), 0, 200000)


def sums(work, ntfs3):
    lines = []
    for where, dirs, files in os.walk('.'):
        for f in files:
            name = os.path.relpath(os.path.join(where, f), '.')
            if name in ('program.exe', 'wsl link') or os.path.islink(name):
                continue
            with open(name, 'rb') as r:
                lines.append(f'{hashlib.sha256(r.read()).hexdigest()}  {name}\n')
    with open(os.path.join(work, 'sums'), 'w', encoding='utf-8') as out:
        out.writelines(sorted(lines, key=lambda l: l[66:].encode()))
    if ntfs3:
        write(os.path.join(work, 'ntfs3'), b'')


def mounted(command, do):
    where = tempfile.mkdtemp()
    if subprocess.run(command + [where]).returncode:
        return False
    os.chdir(where)
    try:
        do()
    finally:
        os.chdir('/')
        subprocess.run(['umount', where], check=True)
        os.rmdir(where)
    return True


def main(disk, work, size):
    work = os.path.abspath(work)
    disk = os.path.abspath(disk)
    names, pieces, scale = (60, 250, 1) if size == 'small' else (3000, 2000, 10)
    if not mounted(['ntfs-3g', '-o', 'compression', disk], lambda: with_ntfs3g(names, pieces, scale)):
        sys.exit('make.py: ntfs-3g cannot mount the volume')
    subprocess.run(['modprobe', 'ntfs3'], stderr=subprocess.DEVNULL)
    loop = [] if os.path.realpath(disk).startswith('/dev/') else ['-o', 'loop']
    ntfs3 = mounted(['mount', '-t', 'ntfs3'] + loop + [disk], with_ntfs3)
    mounted(['ntfs-3g', '-o', 'ro', disk], lambda: sums(work, ntfs3))
    write(os.path.join(work, 'made'), b'')


if __name__ == '__main__':
    if len(sys.argv) != 4:
        sys.exit(__doc__)
    main(*sys.argv[1:])
