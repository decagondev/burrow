"""census-own.py - the system calls of one program's own processes (W29-S01).

Reads an `strace -f -qq` log and prints, one per line and sorted, the names
of the calls made by the traced program and the processes it forks, up to
the moment a process executes another program (`/bin/sh` from subprocess,
say): from that execve on, the process and everything it forks belong to the
other program, whose calls are not the census's (on the host they are
glibc's; on Burrow they are busybox's, counted by its own census). A
child's calls between fork and execve stay the program's own. execve itself
is left out, as in the other censuses.

Usage: python3 tests/regression/census-own.py <strace-log> <program-name>
Docs: docs/04-plan/waves/WAVE-29-python.md.
"""
import re
import sys

LINE = re.compile(r"^(\d+) +(?:<\.\.\. ([a-z_0-9]+) resumed>|([a-z_][a-z0-9_]*)\()(.*)$")
RET = re.compile(r"\) += (-?\d+)")
TARGET = re.compile(r'^"([^"]*)"')
FORKS = {"clone", "clone3", "fork", "vfork"}


def own_calls(path, program):
    foreign = set()     # pids running another program
    exec_target = {}    # pid -> the path of its execve in progress
    names = set()
    for raw in open(path, errors="replace"):
        m = LINE.match(raw.rstrip("\n"))
        if not m:
            continue
        pid, resumed, started, rest = int(m.group(1)), m.group(2), m.group(3), m.group(4)
        call = resumed or started
        ret = RET.search(rest)
        if pid in foreign:
            if call in FORKS and ret and int(ret.group(1)) > 0:
                foreign.add(int(ret.group(1)))
            continue
        if call == "execve":
            if started:
                t = TARGET.match(rest)
                exec_target[pid] = t.group(1) if t else ""
            if ret and ret.group(1) == "0" and not exec_target.get(pid, "").endswith(program):
                foreign.add(pid)
            continue
        if started:
            names.add(started)
    return sorted(names)


if __name__ == "__main__":
    print("\n".join(own_calls(sys.argv[1], sys.argv[2])))
