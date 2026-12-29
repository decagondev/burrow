#!/usr/bin/env python3
"""cut.py - stops Linux's ext4 driver in the middle of its work (W57-S02),
for tests/regression/ext4_interop.sh. Runs as real root, on the host or in
a VM.

  cut.py <work-dir> <rounds> <disk or image>...

Each round mounts a volume, lets three threads make, fill, shorten, rename
and remove files and directories, and after a random moment shuts the
file system down as a power cut would (EXT4_IOC_SHUTDOWN without flushing
the log). What is on the disk then is kept as <work>/cut-<volume>-<round>.img,
and the next round goes on from there. Leaves <work>/cuts-made last.
"""
import fcntl
import os
import random
import shutil
import stat
import struct
import subprocess
import sys
import tempfile
import threading
import time

SHUTDOWN = 0x8004587D  # _IOR('X', 125, __u32)
NO_LOG_FLUSH = 2


def step(r, top, held):
    """One change somewhere below top."""
    d = f'{top}/{r.randrange(6)}'
    name = f'{d}/a file called {r.randrange(60)}'
    what = r.randrange(10)
    if what == 0:  # a directory's blocks freed: a revoke record
        shutil.rmtree(d, ignore_errors=True)
        return
    os.makedirs(d, exist_ok=True)
    if what <= 4:
        with open(name, 'wb') as f:
            f.write(r.randbytes(r.randrange(60000)))
            if r.randrange(4) == 0:
                os.fsync(f.fileno())
    elif what == 5 and os.path.exists(name):
        os.truncate(name, r.randrange(1 + os.path.getsize(name)))
    elif what == 6 and os.path.exists(name):
        os.replace(name, f'{d}/a file called {r.randrange(60)}')
    elif what == 7 and os.path.exists(name):
        os.setxattr(name, 'user.note', r.randbytes(r.randrange(600)))
    elif what == 8:  # open while its name goes: an orphan
        f = open(name, 'wb')
        f.write(r.randbytes(40000))
        os.remove(name)
        held.append(f)
    else:
        with open(f'{d}/pieces', 'wb') as f:
            for i in range(40):
                f.seek(i * 9000)
                f.write(b'piece')


def work(seed, top, held):
    r = random.Random(seed)
    while True:
        try:
            step(r, top, held)
        except FileNotFoundError:
            pass
        except OSError as e:
            if e.errno in (5, 30, 117):  # shut down
                return
            if e.errno != 28:  # full: go on, something is removed soon
                raise


def one_round(disk, where, seed):
    loop = [] if stat.S_ISBLK(os.stat(disk).st_mode) else ['-o', 'loop']
    subprocess.run(['mount', '-t', 'ext4', *loop, disk, where], check=True)
    held = []
    threads = [threading.Thread(target=work, args=(seed + i, f'{where}/{i}', held)) for i in range(3)]
    top = os.open(where, os.O_RDONLY)
    for t in threads:
        t.start()
    time.sleep(random.Random(seed).uniform(0.05, 1.5))
    fcntl.ioctl(top, SHUTDOWN, struct.pack('I', NO_LOG_FLUSH))
    for t in threads:
        t.join()
    os.close(top)
    for f in held:
        try:
            f.close()
        except OSError:
            pass
    subprocess.run(['umount', where], check=True)


def main():
    out, rounds, disks = os.path.abspath(sys.argv[1]), int(sys.argv[2]), sys.argv[3:]
    where = tempfile.mkdtemp()
    for n, disk in enumerate(disks):
        for i in range(rounds):
            one_round(os.path.abspath(disk), where, 1000 * n + 10 * i)
            subprocess.run(['dd', f'if={disk}', f'of={out}/cut-{n}-{i}.img', 'bs=1M', 'conv=sparse',
                            'status=none'], check=True)
            os.chmod(f'{out}/cut-{n}-{i}.img', 0o666)
    os.rmdir(where)
    with open(f'{out}/cuts-made', 'w'):
        pass


main()
