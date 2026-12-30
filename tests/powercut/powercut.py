#!/usr/bin/env python3
"""powercut.py - pulls the plug on Burrow while it works (W57-S06, make
powercut-smoke): an ext4 volume on a virtio, an NVMe and a USB disk in turn,
each an NBD server that loses what was not flushed (lossynbd.py). Burrow
boots from its own image and unpacks, builds, renames and deletes on the
volume (work.sh); at a random moment the disk dies between two writes, and
QEMU is killed. Then e2fsck must be
able to replay a copy and find nothing else to mend, and Burrow, booted
again, must replay the volume itself and find everything whole that it said
was synced. The next cut follows; the last round powers off, and e2fsck -fn
must find the volume whole.

  powercut.py <boot image> <work folder> [cuts a disk, 4] [seed]

The environment is smoke.sh's: QEMU, ACCEL, QEMU_CPU, MEM, SMP.
"""
import os
import random
import re
import shutil
import signal
import subprocess
import sys
import tempfile
import threading
import time

HERE = os.path.dirname(os.path.abspath(__file__))
BOOT_S, STEP_S = 120, 120
DISKS = {
    'virtio': ['-device', 'virtio-blk-pci,drive=cut'],
    'nvme': ['-device', 'nvme,drive=cut,serial=burrow-cut'],
    'usb': ['-device', 'qemu-xhci,id=xhci', '-device', 'usb-storage,bus=xhci.0,drive=cut'],
}


class Failed(Exception):
    pass


def tool(name):
    found = shutil.which(name, path=os.environ['PATH'] + ':/usr/sbin:/sbin')
    if not found:
        print(f'POWERCUT SMOKE SKIP (install {name})')
        sys.exit(0)
    return found


def volume(path):
    """A fresh volume with the work on it."""
    with tempfile.TemporaryDirectory() as d:
        os.mkdir(f'{d}/src')
        r = random.Random(7)
        for i in range(8):
            os.mkdir(f'{d}/src/{i}')
            for k in range(12):
                with open(f'{d}/src/{i}/a file called {k}.txt'.replace(' ', '-'), 'w', encoding='ascii') as f:
                    f.writelines(f'{r.random()}\n' for _ in range(r.randrange(400)))
        os.mkdir(f'{d}/top')
        subprocess.run(['tar', '-cf', f'{d}/top/src.tar', '-C', f'{d}/src', '.'], check=True)
        shutil.copy(f'{HERE}/work.sh', f'{d}/top')
        if os.path.exists(path):
            os.remove(path)
        subprocess.run([tool('mke2fs'), '-q', '-F', '-t', 'ext4', '-b', '4096', '-J', 'size=4', '-L', 'POWERCUT',
                        '-E', 'root_owner=0:0', '-d', f'{d}/top', path, '96M'], check=True)


class Boot:
    """Burrow, with the volume on a disk of the kind asked for."""

    def __init__(self, image, disk, vol, log, seed, extra=()):
        self.sock = tempfile.mktemp(prefix='burrow-cut-')
        self.nbd = subprocess.Popen([sys.executable, f'{HERE}/lossynbd.py', self.sock, vol, str(seed)],
                                    stdout=subprocess.PIPE, text=True)
        self.nbd.stdout.readline()
        kvm = os.environ.get('ACCEL') == 'kvm'
        self.qemu = subprocess.Popen(
            [*os.environ.get('QEMU', 'qemu-system-x86_64').split(), '-machine', 'pc',
             '-cpu', os.environ.get('QEMU_CPU') or ('host' if kvm else 'Broadwell-noTSX-IBRS'),
             '-accel', 'kvm' if kvm else 'tcg,thread=multi', '-m', os.environ.get('MEM', '512M'),
             '-smp', os.environ.get('SMP', '4'), '-no-reboot', '-display', 'none', '-serial', 'stdio',
             '-device', 'isa-debug-exit,iobase=0xf4,iosize=0x04',
             '-drive', f'file={image},format=raw,if=ide,index=0,snapshot=on',
             '-drive', f'file=nbd+unix:///?socket={self.sock},format=raw,if=none,id=cut,cache=writeback', *DISKS[disk], *extra],
            stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        self.text, self.at, self.changed = '', 0, threading.Condition()
        self.log = open(log, 'a', encoding='utf-8')
        self.log.write(f'==== {disk}, {vol}\n')
        self.reader = threading.Thread(target=self.read, daemon=True)
        self.reader.start()

    def read(self):
        while b := os.read(self.qemu.stdout.fileno(), 4096):
            s = b.decode('utf-8', 'replace').replace('\r', '')
            self.log.write(s)
            self.log.flush()
            with self.changed:
                self.text += s
                self.changed.notify_all()

    def wait(self, pattern, seconds):
        """The next match of pattern after the last one."""
        end = time.monotonic() + seconds
        with self.changed:
            while not (m := re.compile(pattern).search(self.text, self.at)):
                if bad := re.search(r'.*(PANIC|FAIL|step \d+ failed).*', self.text):
                    raise Failed(bad.group())
                left = end - time.monotonic()
                if left <= 0 or self.qemu.poll() is not None:
                    raise Failed(f'no {pattern!r}, the last lines:\n' + self.text[-1500:])
                self.changed.wait(min(left, 1))
            self.at = m.end()
            return m

    def type(self, line):
        for c in line + '\n':  # the UART takes 16 bytes at a time
            self.qemu.stdin.write(c.encode())
            self.qemu.stdin.flush()
            time.sleep(0.004)

    def shell(self):
        self.wait('burrow>', BOOT_S)
        self.type('run /bin/busybox sh')
        self.wait('# ', STEP_S)
        self.type('. /mnt/work.sh')
        self.wait('# ', STEP_S)

    def cut(self):
        """Pulls the plug; what the disk says it lost."""
        self.nbd.send_signal(signal.SIGUSR1)
        try:
            said = self.nbd.communicate(timeout=STEP_S)[0].strip()
        except subprocess.TimeoutExpired as e:
            raise Failed('no write came for the cut:\n' + self.text[-1500:]) from e
        finally:
            self.qemu.kill()
        self.end()
        return said

    def end(self):
        self.qemu.wait(STEP_S)
        self.reader.join(STEP_S)
        self.log.close()

    def last(self, what):
        return max((int(n) for n in re.findall(rf'^{what} (\d+)$', self.text, re.M)), default=0)


def judge(vol, replay):
    """e2fsck on vol, or, after a cut, on a copy it may replay the journal of."""
    if replay:
        shutil.copyfile(vol, vol + '.judged')
        vol += '.judged'
        out = subprocess.run([tool('e2fsck'), '-p', vol], capture_output=True, text=True, check=False)
        if out.returncode > 1:
            raise Failed('e2fsck cannot replay it:\n' + out.stdout[-3000:])
    out = subprocess.run([tool('e2fsck'), '-fn', vol], capture_output=True, text=True, check=False)
    if out.returncode:
        raise Failed('e2fsck finds damage:\n' + out.stdout[-3000:])


def pull(image, disk, work, cuts, r):
    vol, log = f'{work}/powercut-{disk}.img', f'{work}/smoke-powercut-{disk}.log'
    if os.path.exists(log):
        os.remove(log)
    volume(vol)
    synced = fsynced = replays = 0
    for n in range(cuts + 1):
        b = Boot(image, disk, vol, log, r.randrange(1 << 30))
        try:
            b.shell()
            replays += 'was not unmounted cleanly' in b.text
            b.type(f'check {synced} {fsynced}')
            found = b.wait(r'checked \d+ \d+: (\d)\n', STEP_S).group(1)
            if found != '0':
                raise Failed(f'after cut {n}, step {synced} synced, {fsynced} fsynced:\n' + b.text[-1500:])
            if n == cuts:
                b.type('exit')
                b.wait('burrow>', STEP_S)
                b.type('poweroff')
                b.end()
                b.nbd.wait(STEP_S)
                judge(vol, replay=False)
                break
            b.type(f'work {synced + 1}')
            b.wait(r'\nsynced \d+\n', STEP_S)
            time.sleep(r.uniform(0, 8))
            if m := re.search(r'.*(PANIC|FAIL|step \d+ failed).*', b.text):
                raise Failed(m.group())
            lost = b.cut()
            synced, fsynced = max(synced, b.last('synced')), max(fsynced, b.last('fsynced'))
            print(f'{disk}, cut {n + 1}: {synced} steps synced; {lost}', flush=True)
            judge(vol, replay=True)
        finally:
            if b.qemu.poll() is None:
                b.qemu.kill()
            b.nbd.kill()
    for left in (vol, vol + '.judged'):
        os.remove(left)
    return synced, replays


def main():
    image, work = sys.argv[1:3]
    cuts = int(sys.argv[3]) if len(sys.argv) > 3 else 4
    seed = int(sys.argv[4]) if len(sys.argv) > 4 else random.randrange(1 << 30)
    print(f'seed {seed}', flush=True)
    tool('mke2fs'), tool('e2fsck')
    os.makedirs(work, exist_ok=True)
    r, steps, replays = random.Random(seed), 0, 0
    for disk in DISKS:
        try:
            s, n = pull(image, disk, work, cuts, r)
        except Failed as e:
            print(f'POWERCUT SMOKE FAIL ({disk}, seed {seed}; {work}/smoke-powercut-{disk}.log): {e}')
            sys.exit(1)
        steps, replays = steps + s, replays + n
    if replays < cuts * len(DISKS) // 2:
        print(f'POWERCUT SMOKE FAIL: only {replays} mounts replayed a journal')
        sys.exit(1)
    print(f'POWERCUT SMOKE PASS ({cuts * len(DISKS)} cuts on {", ".join(DISKS)}; {steps} steps synced and whole, {replays} journals replayed)')


if __name__ == '__main__':
    main()
