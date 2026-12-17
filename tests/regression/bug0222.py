#!/usr/bin/env python3
"""bug0222.py - BUG-0222's test: sendkeys looks for a PANIC or FAIL line in
the serial log at every poll of a wait. A full-screen program's frames are
lines of tens of KB with no newline, and the old pattern
[^\\n]*(PANIC|FAIL)[^\\n]* backtracked over them in quadratic time (43 s
for a 180 KB log after btop), so the waits fell minutes behind the guest.
Here a 200 KB line comes first: the check must find the FAIL line after it,
and say nothing of a log without one, each within a second. Prints BUG-0222
PASS or FAIL. Docs: docs/living/BUGS_AND_MITIGATIONS.md.
"""
import os
import sys
import time

sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', 'smoke'))
import sendkeys  # noqa: E402

FRAME = b'\x1b[1;1f' + b'\xe2\x94\x80 cpu 12% ' * 20000   # one long line, as btop draws


def main():
    cases = [(FRAME + b'\n[test] FAIL: something\nmore\n', b'[test] FAIL: something'),
             (FRAME + b'\nall well\n' + FRAME, None),
             (b'start\nPANIC at the disco\n' + FRAME, b'PANIC at the disco')]
    for data, want in cases:
        t = time.time()
        got = sendkeys.failed_line(data)
        took = time.time() - t
        if got != want or took > 1.0:
            print(f'BUG-0222 FAIL: failed_line gave {got!r} (want {want!r}) in {took:.2f} s')
            sys.exit(1)
    print('BUG-0222 PASS (PANIC and FAIL lines found after 200 KB lines, each in under a second)')


if __name__ == '__main__':
    main()
