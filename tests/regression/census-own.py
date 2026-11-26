"""census-own.py - the system calls of one program's own processes (W29-S01).

Reads an `strace -f -qq` log and prints, one per line and sorted, the names
of the calls made by the traced program and the processes it forks, up to
the moment a process executes another program (`/bin/sh` from subprocess,
say): from that execve on, the process and everything it forks belong to the
other program, whose calls are not the census's (on the host they are
glibc's; on Burrow they are busybox's, counted by its own census). A
child's calls between fork and execve stay the program's own. execve itself
is left out, as in the other censuses. W30-S01: a <program> with a slash
is a directory, and every program under it is the census's own (a
toolchain: gcc, cc1, as, ld, make), wherever it is started from, so a
process that executes one of them is counted again even when /bin/sh
started it (make runs its recipes through the host's shell). W34-S06: a
child's first lines can come before its parent's fork returns in the log
(python's subprocess vforks with clone3), so a first pass learns every
child's parent and a child takes its parent's side when it first appears.

Usage: python3 tests/regression/census-own.py <strace-log> <program-name | dir/>
Docs: docs/04-plan/waves/WAVE-29-python.md, WAVE-30-gcc.md.
"""
import re
import sys

LINE = re.compile(r"^(\d+) +(?:<\.\.\. ([a-z_0-9]+) resumed>|([a-z_][a-z0-9_]*)\()(.*)$")
RET = re.compile(r"\) += (-?\d+)")
TARGET = re.compile(r'^"([^"]*)"')
FORKS = {"clone", "clone3", "fork", "vfork"}


def parents(path):
    """Each forked pid's parent, from the fork calls' results."""
    out = {}
    for raw in open(path, errors="replace"):
        m = LINE.match(raw.rstrip("\n"))
        if m and (m.group(2) or m.group(3)) in FORKS:
            ret = RET.search(m.group(4))
            if ret and int(ret.group(1)) > 0:
                out[int(ret.group(1))] = int(m.group(1))
    return out


def own_calls(path, program):
    prefix = "/" in program  # W30-S01: every program under a directory
    parent = parents(path)
    seen = set()        # pids met so far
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
        if pid not in seen:  # W34-S06: a child is its parent's side from its first line
            seen.add(pid)
            if parent.get(pid) in foreign:
                foreign.add(pid)
        if pid in foreign and prefix and call == "execve":
            if started:
                t = TARGET.match(rest)
                exec_target[pid] = t.group(1) if t else ""
            if ret and ret.group(1) == "0" and exec_target.get(pid, "").startswith(program):
                foreign.discard(pid)
            continue
        if pid in foreign:
            if call in FORKS and ret and int(ret.group(1)) > 0:
                foreign.add(int(ret.group(1)))
            continue
        if call == "execve":
            if started:
                t = TARGET.match(rest)
                exec_target[pid] = t.group(1) if t else ""
            target = exec_target.get(pid, "")
            mine = target.startswith(program) if prefix else target.endswith(program)
            if ret and ret.group(1) == "0" and not mine:
                foreign.add(pid)
            continue
        if started:
            names.add(started)
    return sorted(names)


if __name__ == "__main__":
    print("\n".join(own_calls(sys.argv[1], sys.argv[2])))
