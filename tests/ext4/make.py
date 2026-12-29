#!/usr/bin/env python3
"""make.py - fills ext3 and ext4 volumes through Linux's own driver with
what kernel/fs/ext2 must read (W57-S01), and writes down every name as the
driver shows it after a second mount, in the lines of kernel/cmd/lsext's
"all". Runs as real root, on the host or in a VM, for
tests/regression/ext4_interop.sh.

  make.py <work-dir> <disk or image>...
  make.py --check <work-dir> <disk or image>...

On each volume: files in thousands of pieces, blocks set aside and never
written, a sparse file past 4 GiB, a directory with an index of its own,
long and short links, devices, a pipe and a socket, attributes in the inode
and in a block, owners past 65535, dates past 2038 and before 1970, and the
gaps many removed files leave. Leaves <work>/lines-<n> for the n-th volume,
and <work>/made last.

--check (W57-S04) is for volumes the kernel's writer changed: the lines as
the driver shows them go to <work>/seen-<n>, then the driver changes files
itself, and shows them again in <work>/lines-<n>; <work>/checked last.
"""
import hashlib
import os
import random
import socket
import stat
import subprocess
import sys
import tempfile

BLOCK = 4096


def write(name, data, mode='wb'):
    with open(name, mode) as f:
        f.write(data)


def noise(size, seed=None):
    return random.Random(size if seed is None else seed).randbytes(size)


def in_pieces(count):
    """Two files that grow in turns, each block on the disk at once: neither
    gets two blocks in a row."""
    data = noise(count * BLOCK)
    with open('in pieces', 'wb', buffering=0) as a, open('between', 'wb', buffering=0) as b:
        for i in range(count):
            for f in (a, b):
                f.seek(2 * i * BLOCK)
                f.write(data[i * BLOCK:(i + 1) * BLOCK])
            if i % 8 == 0:
                os.fdatasync(a.fileno())
                os.fdatasync(b.fileno())


def fill(extents):
    write('small', b'small\n')
    write('empty', b'')
    write('big', noise(3 << 20))
    in_pieces(3000)
    with open('sparse', 'wb') as f:  # a double and a triple indirect block's worth away
        for at in (0, 70 << 20, (5 << 30) + 12345):
            f.seek(at)
            f.write(b'here')
        f.truncate((5 << 30) + 100000)
    if extents:
        with open('set aside', 'wb') as f:
            os.posix_fallocate(f.fileno(), 0, 1 << 20)
            f.seek(300000)
            f.write(noise(5000))
    os.makedirs('many')
    for i in range(12000):
        write(f'many/a name of some length, number {i}', b'%d\n' % i if i % 100 == 0 else b'')
    for i in range(0, 12000, 7):
        os.remove(f'many/a name of some length, number {i}')
    os.makedirs('deep/' + '/'.join(str(i) for i in range(30)))
    write('deep/' + '/'.join(str(i) for i in range(30)) + '/down here', b'found\n')
    os.symlink('small', 'link')
    os.symlink('x' * 59, 'link of 59')
    os.symlink('x' * 60, 'link of 60')
    os.symlink('./' * 400 + 'small', 'long link')
    os.link('big', 'deep/the big one')
    os.mknod('null', 0o666 | stat.S_IFCHR, os.makedev(1, 3))
    os.mknod('disk', 0o660 | stat.S_IFBLK, os.makedev(259, 70000))
    os.mkfifo('pipe', 0o600)
    s = socket.socket(socket.AF_UNIX)
    s.bind('socket')
    s.close()
    write('owned', b'by somebody\n')
    os.chown('owned', 100000, 4000000000)
    os.chmod('owned', 0o6751)
    os.chmod('many', 0o1777)
    write('2100', b'')
    os.utime('2100', ns=(0, 4102444800 * 10**9 + 123456789))
    write('1960', b'')
    os.utime('1960', ns=(0, -315619200 * 10**9 + 987654321))
    os.setxattr('small', 'user.note', b'in the inode')
    os.setxattr('big', 'user.note', b'in the inode')
    os.setxattr('big', 'user.larger', noise(700))
    os.setxattr('many', 'trusted.kept', b'by root')
    for name in ('Grüße aus Zürich 😀', 'n' * 255, ' ', '-rf', 'a\nb'.replace('\n', '\t')):
        write(name, name.encode())


def describe(name):
    st = os.lstat(name)
    line = (f'{go_mode(st.st_mode)} {st.st_uid} {st.st_gid} {st.st_nlink} {st.st_size} '
            f'{st.st_mtime_ns} {st.st_rdev} {name}')
    if stat.S_ISLNK(st.st_mode):
        return line + ' -> ' + os.readlink(name)
    if stat.S_ISREG(st.st_mode):
        with open(name, 'rb') as f:
            line += ' ' + hashlib.file_digest(f, 'sha256').hexdigest()
    for x in sorted(os.listxattr(name, follow_symlinks=False)):
        line += f' {x}={hashlib.sha256(os.getxattr(name, x, follow_symlinks=False)).hexdigest()}'
    return line


def go_mode(mode):
    """The mode as Go's fs.FileMode prints it."""
    kind = {stat.S_IFDIR: 'd', stat.S_IFLNK: 'L', stat.S_IFBLK: 'D', stat.S_IFCHR: 'Dc',
            stat.S_IFIFO: 'p', stat.S_IFSOCK: 'S'}.get(stat.S_IFMT(mode), '')
    bits = ('u' if mode & stat.S_ISUID else '') + ('g' if mode & stat.S_ISGID else '')
    if 'c' in kind:
        kind, bits = 'D', bits + 'c'
    if mode & stat.S_ISVTX:
        bits += 't'
    order = 'dalTLDpSugct'
    front = ''.join(sorted(kind + bits, key=order.index)) or '-'
    return front + ''.join(c if mode >> (8 - i) & 1 else '-' for i, c in enumerate('rwxrwxrwx'))


def lines():
    names = [b'.']
    for top, dirs, files in os.walk(b'.'):
        names += [os.path.relpath(os.path.join(top, n), b'.') for n in dirs + files]
    return [describe(os.fsdecode(n)) for n in sorted(names)]


def mount(disk, where):
    loop = [] if stat.S_ISBLK(os.stat(disk).st_mode) else ['-o', 'loop']
    subprocess.run(['mount', '-t', 'ext4', *loop, disk, where], check=True)
    os.chdir(where)


def unmount(where):
    os.chdir('/')
    subprocess.run(['umount', where], check=True)


def change():
    """What the driver does to files somebody else wrote: goes on writing
    them, cuts them, fills their holes, takes them away."""
    r = random.Random(4)
    names = sorted(os.path.join(top, f) for top, _, files in os.walk('churn') for f in files)
    names = [n for n in names if stat.S_ISREG(os.lstat(n).st_mode)]
    for i, name in enumerate(names):
        size = os.path.getsize(name)
        if i % 5 == 0:
            write(name, noise(9000, i), 'ab')
        elif i % 5 == 1:
            os.truncate(name, r.randrange(size + 1))
        elif i % 5 == 2:
            with open(name, 'r+b') as f:
                f.seek(r.randrange(size + 1))
                f.write(noise(5000, i))
        elif i % 5 == 3:
            os.remove(name)
    for i in range(200):
        write(f'churn/by Linux {i}', b'%d\n' % i)


def check(work, disks):
    for n, disk in enumerate(disks):
        where = tempfile.mkdtemp()
        for out in ('seen', 'lines'):
            mount(disk, where)
            if out == 'lines':
                change()
                unmount(where)
                mount(disk, where)
            with open(f'{work}/{out}-{n}', 'w', encoding='utf-8') as f:
                f.write('\n'.join(lines()) + '\n')
            unmount(where)
        os.rmdir(where)
    write(f'{work}/checked', b'')


def main():
    if sys.argv[1] == '--check':
        check(os.path.abspath(sys.argv[2]), [os.path.abspath(d) for d in sys.argv[3:]])
        return
    work, disks = os.path.abspath(sys.argv[1]), [os.path.abspath(d) for d in sys.argv[2:]]
    for n, disk in enumerate(disks):
        where = tempfile.mkdtemp()
        mount(disk, where)
        fill(extents=n > 0)
        unmount(where)
        mount(disk, where)
        with open(f'{work}/lines-{n}', 'w', encoding='utf-8') as f:
            f.write('\n'.join(lines()) + '\n')
        unmount(where)
        os.rmdir(where)
    write(f'{work}/made', b'')


main()
