"""compare.py - Burrow's gdb lines against the host's (W35-S06).

Reads the "gd:<script>: <line>" lines tests/gdb/run.sh printed on the host
(a file) and on Burrow (the serial log) and wants each script's output the
same once the things that may differ are named: addresses (0x...), process
and thread ids (LWP N, process N, Thread N's system id), source paths (only
a file's name is kept), and the line gdb prints when a thread starts or
exits, whose order depends on the scheduler, and the name of a frame
without debug information (libc's: where a waiting thread sits in it
depends on the scheduler too). Prints one "GDB COMPARE PASS/FAIL" line, and for a failure the first differing line of each
script. Never changes either input.
Docs: docs/04-plan/waves/WAVE-35-debugging.md (S06).

Usage: python3 tests/gdb/compare.py <host-lines> <burrow-serial-log>
"""
import re
import sys

PREFIX = re.compile(r"gd:([a-z]+): (.*)$")
DROP = re.compile(r"^\[(New LWP|LWP \d+ exited|New Thread|Thread .* exited)")
RULES = [
    (re.compile(r"0x[0-9a-f]+"), "0xADDR"),
    (re.compile(r"\bLWP \d+"), "LWP N"),
    (re.compile(r"\bprocess \d+"), "process N"),
    (re.compile(r"(/[^\s:,()]+/)([^/\s:,()]+\.c)\b"), r"\2"),
    # a frame without debug information is libc's, and where a waiting
    # thread sits in it (__wait, pthread_barrier_wait) depends on scheduling
    (re.compile(r"0xADDR in [A-Za-z_][A-Za-z0-9_]* \(\)$"), "0xADDR in (libc) ()"),
]


def read(path):
    out = {}
    for raw in open(path, errors="replace"):
        m = PREFIX.search(raw.rstrip("\r\n"))
        if not m:
            continue
        line = m.group(2).rstrip()
        if DROP.match(line):
            continue
        for pat, rep in RULES:
            line = pat.sub(rep, line)
        out.setdefault(m.group(1), []).append(re.sub(r"\s+", " ", line))
    return out


def main():
    host, burrow = read(sys.argv[1]), read(sys.argv[2])
    failures = []
    for script in sorted(host):
        want, got = host[script], burrow.get(script, [])
        for i in range(max(len(want), len(got))):
            w = want[i] if i < len(want) else "(nothing)"
            g = got[i] if i < len(got) else "(nothing)"
            if w != g:
                failures.append("%s line %d:\n  host:   %s\n  burrow: %s" % (script, i + 1, w, g))
                break
    if failures:
        print("GDB COMPARE FAIL (%d scripts differ)" % len(failures))
        for f in failures:
            print("  " + f)
        sys.exit(1)
    print("GDB COMPARE PASS (%d scripts, %d lines as on the host)" % (len(host), sum(map(len, host.values()))))


if __name__ == "__main__":
    main()
