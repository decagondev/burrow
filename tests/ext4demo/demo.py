#!/usr/bin/env python3
"""demo.py - the M57 demo (W57-S08, make ext4-demo-smoke): a Linux disk, and
a pulled plug. Burrow boots from an ext4 root on a disk that loses what was
not flushed (tests/powercut/lossynbd.py); burrow logs in and builds Lua, and
the power goes in the middle of the second build. It boots again with no
e2fsck between: everything synced is whole, and the build is done again. The
power goes once more, and the disk moves to Linux, whose driver replays
Burrow's journal, finds the same files, runs the Lua Burrow built, adds files
and is cut off as well. Burrow replays Linux's journal and reads them. Then
e2fsck -fn must find nothing.

  demo.py <boot image> <root disk> <work folder> <seed or ''> <QEMU's other disks>...

<root disk> is changed: a copy the caller made. Linux's part needs sudo
without a password, or vng and a kernel in /boot; it says when it did not
run. The environment is smoke.sh's.
"""
import os
import random
import re
import shutil
import subprocess
import sys
import time

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, f'{HERE}/../powercut')
from powercut import Boot, Failed, judge, tool  # noqa: E402

BUILD_S = 600


class Day(Boot):
    def line(self, pattern, seconds):
        """The next whole line that is pattern (bash puts ESC [ ? 2004 l first)."""
        return self.wait(r'(?m)^(?:\x1b\[\?2004l)?(' + pattern + ')$', seconds).group(1)

    def login(self):
        self.wait('login: ', 120)
        self.type('burrow')
        self.wait('Password: ', 60)
        self.type('burrow')
        self.wait(r'\$ ', 60)
        self.type('. /mnt/day.sh')
        self.wait(r'\$ ', 60)


def to_replay(vol):
    out = subprocess.run([tool('dumpe2fs'), '-h', vol], capture_output=True, text=True, check=True).stdout
    return 'needs_recovery' in out


def cut_and_look(b, vol, after, r):
    b.line(after, BUILD_S)
    time.sleep(r.uniform(0.5, 4))
    print('  the power goes: ' + b.cut(), flush=True)
    if not to_replay(vol):
        raise Failed('nothing in the journal after the cut')


def linux(vol, work):
    """Linux's part; None if this machine cannot do it."""
    done = f'{work}/linux-done'
    if os.path.exists(done):
        os.remove(done)
    kernel = subprocess.run([f'{HERE}/../regression/newest_kernel.sh'], capture_output=True, text=True, check=True).stdout.strip()
    script, vol, folder = f'{HERE}/linux.py', os.path.abspath(vol), os.path.abspath(work)
    sudo = shutil.which('sudo') and not subprocess.run(['sudo', '-n', 'true'], capture_output=True, check=False).returncode
    if sudo:
        cmd = ['sudo', '-n', 'python3', '-I', script, folder, vol]
    elif kernel and shutil.which('vng'):
        cmd = ['vng', '-r', kernel, '--user', 'root', '--rw', '--disk', vol, '--', 'python3', '-I', script, folder, '/dev/vda']
    else:
        return None
    out = subprocess.run(cmd, stdin=subprocess.DEVNULL, capture_output=True, text=True, errors='replace', timeout=600, check=False)
    if not os.path.exists(done):
        raise Failed('Linux: ' + (out.stdout + out.stderr)[-3000:])
    with open(done, encoding='utf-8') as f:
        return f.read()


def demo(image, vol, work, r, disks):
    log = f'{work}/smoke-ext4-demo.log'
    if os.path.exists(log):
        os.remove(log)
    extra = [w for d in disks for w in ('-drive', f'file={d},format=raw,if=virtio,snapshot=on')]
    boots = []

    def boot():
        boots.append(Day(image, 'virtio', vol, log, r.randrange(1 << 30), extra))
        boots[-1].login()
        if not re.search(r'ext4 volume "BURROWROOT" mounted at / .*read-write', boots[-1].text):
            raise Failed('the root is not ext4')
        if (len(boots) > 1) != ('"BURROWROOT" was not unmounted cleanly' in boots[-1].text):
            raise Failed(f'boot {len(boots)}: the journal, replayed or not')
        return boots[-1]
    try:
        print('Burrow boots from ext4 and builds Lua', flush=True)
        b = boot()
        b.type('morning')
        b.line(r'lua says 42', BUILD_S)
        b.line(r'safe first', BUILD_S)
        cut_and_look(b, vol, 'compiling second', r)
        if '\nbuilt second' in b.text:
            raise Failed('the build was over before the cut')
        print('Burrow boots again, no e2fsck between', flush=True)
        b = boot()
        b.type('noon')
        print('  ' + b.line(r'whole first: \d+ files', 120), flush=True)
        b.line(r'safe second', BUILD_S)
        b.type('idle')
        cut_and_look(b, vol, 'compiling third', r)
        seen = linux(vol, work)
        if seen:
            print(f'Linux mounts the disk: {seen}; it is cut off too', flush=True)
            if not to_replay(vol):
                raise Failed("nothing in Linux's journal after its cut")
        print('Burrow boots from the disk again', flush=True)
        b = boot()
        b.type('evening' if seen else 'whole first; whole second; says second')
        b.line(r'whole first: \d+ files', 120)
        b.line(r'whole second: \d+ files', 120)
        if seen:
            print('  ' + b.line(r'whole from-linux: 300 files', 120), flush=True)
        b.line('lua says 42', 60)
        b.type('exit')
        b.wait('burrow>', 60)
        b.type('poweroff')
        b.end()
        b.nbd.wait(60)
        judge(vol, replay=False)
        return seen
    finally:
        for b in boots:
            if b.qemu.poll() is None:
                b.qemu.kill()
            b.nbd.kill()


def main():
    image, vol, work, seed = sys.argv[1:5]
    seed = int(seed) if seed else random.randrange(1 << 30)
    print(f'seed {seed}', flush=True)
    try:
        seen = demo(image, vol, work, random.Random(seed), sys.argv[5:])
    except Failed as e:
        print(f'EXT4 DEMO FAIL (seed {seed}; {work}/smoke-ext4-demo.log): {e}')
        sys.exit(1)
    left_out = '' if seen else "; Linux's part not run: it needs sudo, or vng and a kernel in /boot"
    print(f'EXT4 DEMO PASS (an ext4 root, two cuts of ours{" and one of Linux" if seen else ""}, all that was synced whole{left_out})')


main()
