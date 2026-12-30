#!/usr/bin/env python3
"""linux.py - Linux's hour with Burrow's disk in the M57 demo (W57-S08), run
as real root by tests/ext4demo/demo.py, on the host or in a VM.

  linux.py <work folder> <disk or image>

Mounts the volume with Linux's own ext4 driver, which replays Burrow's
journal; checks the files burrow synced by their sums, runs the Lua that
Burrow built, adds files to burrow's home and syncs, goes on writing, and
shuts the file system down as a power cut would, without flushing the log.
Leaves <work>/linux-done with what it saw, or nothing.
"""
import fcntl
import hashlib
import os
import random
import stat
import struct
import subprocess
import sys
import tempfile

SHUTDOWN = 0x8004587D  # _IOR('X', 125, __u32)
NO_LOG_FLUSH = 2
BURROW = 1000


def check(home, name):
    with open(f'{home}/{name}.sums', encoding='utf-8') as f:
        lines = f.read().splitlines()
    for line in lines:
        want, path = line.split('  ', 1)
        with open(f'{home}/{path}', 'rb') as f:
            if hashlib.file_digest(f, 'sha256').hexdigest() != want:
                raise SystemExit(f'{path} is not what Burrow wrote')
    if len(lines) < 50:
        raise SystemExit(f'only {len(lines)} files in {name}.sums')
    return len(lines)


def add(home):
    r, sums = random.Random(57), []
    os.mkdir(f'{home}/from-linux')
    for i in range(300):
        name, data = f'from-linux/file number {i}', r.randbytes(r.randrange(40000))
        with open(f'{home}/{name}', 'wb') as f:
            f.write(data)
        sums.append(f'{hashlib.sha256(data).hexdigest()}  {name}\n')
    with open(f'{home}/from-linux.sums', 'w', encoding='utf-8') as f:
        f.writelines(sums)
    for top, dirs, files in os.walk(f'{home}/from-linux'):
        for n in ['.', *dirs, *files]:
            os.chown(os.path.join(top, n), BURROW, BURROW)


def main():
    work, disk = os.path.abspath(sys.argv[1]), os.path.abspath(sys.argv[2])
    where = tempfile.mkdtemp()
    loop = [] if stat.S_ISBLK(os.stat(disk).st_mode) else ['-o', 'loop']
    subprocess.run(['mount', '-t', 'ext4', *loop, disk, where], check=True)
    top = os.open(where, os.O_RDONLY)
    try:
        home = f'{where}/home/burrow'
        seen = check(home, 'first') + check(home, 'second')
        said = subprocess.run([f'{home}/second/src/lua', '-e', 'print(_VERSION, 6 * 7)'],
                              capture_output=True, text=True, check=True).stdout.split()
        add(home)
        os.sync()
        for i in range(50):  # never synced: there or not, but never half
            with open(f'{home}/from-linux/late {i}', 'wb') as f:
                f.write(b'late\n' * 3000)
    finally:
        fcntl.ioctl(top, SHUTDOWN, struct.pack('I', NO_LOG_FLUSH))
        os.close(top)
        subprocess.run(['umount', where], check=True)
        os.rmdir(where)
    with open(f'{work}/linux-done', 'w', encoding='utf-8') as f:
        f.write(f'{seen} files whole, {" ".join(said)}')


main()
