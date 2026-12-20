#!/usr/bin/env python3
"""bug0239.py - BUG-0239's test: cache-demo-check.py judged Burrow's page
cache by the warm run's speed-up, which on a host holding the disk images in
its own cache is small however well the guest caches (the read 1.2x, node
1.6x, on the Alienware alone). With each run's disk reads in the log, a
warm run that reads almost nothing passes at any speed-up, and one that
reads the disk again fails however fast it was. A log without them is
judged by the floors as before. Prints BUG-0239 PASS or FAIL. Docs:
docs/living/BUGS_AND_MITIGATIONS.md.
"""
import importlib.util
import os
import sys
import tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
spec = importlib.util.spec_from_file_location('cdc', os.path.join(HERE, '..', 'smoke', 'cache-demo-check.py'))
cdc = importlib.util.module_from_spec(spec)
spec.loader.exec_module(cdc)

# what, cold ms, warm ms (the Alienware's run: warm within budget, speed-ups under the floors)
TIMES = [('node', 660, 400), ('python', 100, 80), ('gedit', 1050, 832), ('read', 15540, 12620)]


def log(disk):
    """a cache-demo serial log with the md5 three times, TIMES and disk's reads."""
    md5 = cdc.hashlib.md5()
    c = cdc.chunk()
    for _ in range(cdc.CHUNKS):
        md5.update(c)
    lines = [f'{md5.hexdigest()}  /mnt/big'] * 3 + ['cache: write once', 'real 0m 20.00s']
    for what, cold, warm in TIMES:
        for w, ms in (('cold', cold), ('warm', warm)):
            lines.append(f'cache: {what} {w}')
            lines.append(f'xfocus: gedit up-ms {ms}' if what == 'gedit' else f'real 0m {ms / 1000:.2f}s')
            if disk is not None:
                lines.append(f'cache: disk {what} {w} {disk[w]}')
    return '\n'.join(lines) + '\n'


def verdict(text):
    with tempfile.TemporaryDirectory() as d:
        p = os.path.join(d, 'serial.log')
        with open(p, 'w') as f:
            f.write(text)
        with open(os.devnull, 'w') as null:
            out, sys.stdout = sys.stdout, null
            try:
                return cdc.check(p)
            finally:
                sys.stdout = out


def main():
    os.environ['ACCEL'] = 'kvm'
    cases = [({'cold': 200000, 'warm': 24}, 0, 'a warm run that read 24 sectors'),
             ({'cold': 200000, 'warm': 190000}, 1, 'a warm run that read the disk again'),
             ({'cold': 100, 'warm': 0}, 1, 'a cold run that never read the disk'),
             (None, 1, 'a log without disk reads, under the floors')]
    for disk, want, what in cases:
        got = verdict(log(disk))
        if got != want:
            print(f'BUG-0239 FAIL: {what} gave {got}, want {want}')
            sys.exit(1)
    print('BUG-0239 PASS (a warm run is judged by what it read from the disks, not by the host-bound speed-up)')


if __name__ == '__main__':
    main()
