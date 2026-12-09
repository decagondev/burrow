#!/usr/bin/env python3
"""cache-demo-check.py - make cache-demo-smoke's chunk and its checks (W33-S05).

Usage: cache-demo-check.py chunk <dir>   write <dir>/chunk, the 1 MiB the
                                         demo writes 1024 times
       cache-demo-check.py check <log>   check the demo's serial log

check wants the md5 of 1024 chunks (the 1 GiB file the guest wrote) beside
/mnt/big three times (a cold read, a warm one, a read after memtest), and
each timed run within its budget per ACCEL (exported by the Makefile):
node, python3 and gedit cold and warm with the warm run's speed-up, the
write and the reads. The runs are parsed by tests/smoke/cache-budgets.py's
runs(). It never boots anything. Docs: docs/04-plan/waves/WAVE-33-file-cache.md.
"""
import hashlib
import importlib.util
import os
import sys

CHUNK_BYTES = 1 << 20
CHUNKS = 1024

# what: {accel: (most allowed ms for the warm run, or the one run, and the
# least speed-up of warm over cold, 0 for none)}, what it is. Quiet KVM
# runs measured node 180 ms warm, python3 90 ms, gedit 1.2 s, the write 26 s
# and a warm read 11 s; the budgets leave room for make test-par's load,
# where four boots share the host (node 650 ms, the write 98 s), and the
# floors still fail a cache that keeps nothing (warm as slow as cold).
BUDGETS = {
    'node': ({'kvm': (1500, 2.0), 'tcg': (10000, 1.5)}, 'node -e 0'),
    'python': ({'kvm': (1000, 1.2), 'tcg': (8000, 1.1)}, 'python3 -c pass'),
    'gedit': ({'kvm': (5000, 1.3), 'tcg': (30000, 1.05)}, "gedit's start to its window"),
    'write': ({'kvm': (180000, 0), 'tcg': (300000, 0)}, 'a 1 GiB file written from 1024 chunks and synced'),
    'read': ({'kvm': (40000, 1.5), 'tcg': (240000, 1.1)}, 'md5sum of the 1 GiB file (busybox reads it in small pieces, a system call each: R-09)'),
}


def chunk():
    """The chunk: SHA-256 of a counter, so every MiB is the same and known."""
    return b''.join(hashlib.sha256(i.to_bytes(4, 'little')).digest() for i in range(CHUNK_BYTES // 32))


def runs(text):
    path = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'cache-budgets.py')
    spec = importlib.util.spec_from_file_location('cache_budgets', path)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod.runs(text)


def check(log):
    text = open(log, errors='replace').read()
    c = chunk()
    md5 = hashlib.md5()
    for _ in range(CHUNKS):
        md5.update(c)
    want = f'{md5.hexdigest()}  /mnt/big'
    seen = text.count(want)
    failed = seen < 3
    print(f"CACHE DEMO {'ok  ' if not failed else 'FAIL'} the 1 GiB file's md5 {want.split()[0]} read {seen} times (want 3)")
    got, accel = runs(text), os.environ.get('ACCEL', 'tcg')
    for what, (per, desc) in BUDGETS.items():
        limit, floor = per.get(accel, per['tcg'])
        once = got.get((what, 'once'))
        cold, warm = got.get((what, 'cold')), got.get((what, 'warm'))
        if once is not None:
            ok = once <= limit
            print(f"CACHE DEMO {'ok  ' if ok else 'OVER'} {what} {once:g} ms (budget {limit:g} ms on {accel}: {desc})")
        elif cold is not None and warm is not None:
            up = cold / warm if warm else float('inf')
            ok = warm <= limit and up >= floor
            print(f"CACHE DEMO {'ok  ' if ok else 'OVER'} {what} cold {cold:g} ms, warm {warm:g} ms, {up:.1f}x "
                  f"(warm budget {limit:g} ms on {accel}, at least {floor:g}x: {desc})")
        else:
            ok = False
            print(f'CACHE DEMO MISSING {what} ({desc})')
        failed |= not ok
    return 1 if failed else 0


def main():
    if len(sys.argv) == 3 and sys.argv[1] == 'chunk':
        with open(os.path.join(sys.argv[2], 'chunk'), 'wb') as f:
            f.write(chunk())
        return 0
    if len(sys.argv) == 3 and sys.argv[1] == 'check':
        return check(sys.argv[2])
    print(__doc__, file=sys.stderr)
    return 2


if __name__ == '__main__':
    sys.exit(main())
