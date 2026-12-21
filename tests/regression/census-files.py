#!/usr/bin/env python3
"""census-files.py - what a call census does not count (W52-S01): the
/proc and /sys paths a program opens, stats or reads a link of, and the
ioctl requests it makes, from `strace -f -s 256` logs. Qt taught in W15
that a missing file (not a missing call) can be what stops a program.

Prints one entry per line, sorted: a path with each run of digits after a
/proc or /sys component made `N` (pids, CPUs, fds), or `ioctl <REQUEST>` as
strace names it. Reads only the logs named; writes only to stdout.

Usage: python3 tests/regression/census-files.py <strace-log>...
Docs: docs/04-plan/waves/WAVE-52-alpine-containers.md (S01).
"""
import re
import sys

PATH_CALLS = ('open', 'openat', 'openat2', 'access', 'faccessat', 'faccessat2', 'stat', 'lstat',
              'newfstatat', 'statx', 'readlink', 'readlinkat', 'statfs', 'execve')
CALL = re.compile(r'^\d+ +([a-z_0-9]+)\((.*)$')
PATH = re.compile(r'"(/(?:proc|sys)(?:/[^"]*)?)"')
IOCTL = re.compile(r'^\d+, ([A-Z_][A-Z0-9_]*|_IOC\([^)]*\))')


def normal(path):
    path = path.rstrip('/') or '/'
    path = re.sub(r'/\d+-\d+(?:\.\d+)*(?=/|$)', '/N-N', path)  # USB ports: /sys/bus/usb/devices/1-14 (W53-S01)
    path = re.sub(r'/\d+(?=/|$)', '/N', path)                  # /proc/1234, /fd/12
    return re.sub(r'(?<=[a-z])\d+(?=/|$)', 'N', path)         # cpu0, policy3, card1


def entries(log):
    out = set()
    for raw in open(log, errors='replace'):
        m = CALL.match(raw)
        if not m:
            continue
        call, rest = m.groups()
        if call in PATH_CALLS:
            p = PATH.search(rest)
            if p:
                out.add(normal(p.group(1)))
        elif call == 'ioctl':
            i = IOCTL.match(rest)
            if i:
                out.add('ioctl ' + i.group(1))
    return out


def main():
    seen = set()
    for log in sys.argv[1:]:
        seen |= entries(log)
    for e in sorted(seen):
        print(e)


if __name__ == '__main__':
    main()
