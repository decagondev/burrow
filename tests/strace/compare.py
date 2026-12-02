"""compare.py - Burrow's strace lines against the host's (W35-S04).

Reads the "sf:<case>: <line>" lines tests/strace/trace-fixed.sh printed on
the host (a file) and on Burrow (the serial log) and wants every case's
trace the same once the numbers that may differ are named: addresses
(0x...), process ids (each pid in a trace, in the order met, becomes P1,
P2, ..: set_tid_address's and getpid's results, fork's, kill's and wait4's
arguments, si_pid), si_uid, si_utime and si_stime, and execve's arguments
and environment (the program's path differs). With -f (the "fork" case) the
lines of each process are compared on their own, an "<unfinished ...>" line
joined with its "<... resumed>" one, since the processes interleave
differently on every run. Prints one "STRACE COMPARE PASS/FAIL" line, and
for a failure the first differing lines of each case. Never changes either
input. Docs: docs/04-plan/waves/WAVE-35-debugging.md (S04).

Usage: python3 tests/strace/compare.py <host-lines> <burrow-serial-log>
"""
import re
import sys

PREFIX = re.compile(r"sf:([a-z]+): (.*)$")
PIDLINE = re.compile(r"^(\d+) +(.*)$")
UNFINISHED = re.compile(r"^(.*) <unfinished \.\.\.>$")
RESUMED = re.compile(r"^<\.\.\. [a-z_0-9]+ resumed>(.*)$")
EXECVE = re.compile(r"^execve\(.*\) += (.*)$")
PIDARG = re.compile(r"(?:si_pid=|^kill\(|^wait4\()(\d+)")
PIDRET = re.compile(r"^(set_tid_address|getpid|fork|vfork|clone|wait4)\(.*\) += (\d+)$")


def read_cases(path):
    cases = {}
    for raw in open(path, errors="replace"):
        m = PREFIX.search(raw.rstrip("\r\n"))
        if m:
            cases.setdefault(m.group(1), []).append(m.group(2).rstrip())
    return cases


def per_process(lines, forked):
    """Lines by process, unfinished calls joined with their resumption."""
    procs, order, pending = {}, [], {}
    for line in lines:
        pid = "0"
        if forked:
            m = PIDLINE.match(line)
            if not m:
                continue
            pid, line = m.group(1), m.group(2)
        if pid not in procs:
            procs[pid] = []
            order.append(pid)
        u = UNFINISHED.match(line)
        r = RESUMED.match(line)
        if u:
            pending[pid] = u.group(1)
            continue
        if r and pid in pending:
            line = pending.pop(pid) + r.group(1)
        procs[pid].append(re.sub(r"\s+= ", " = ", line))
    return [(pid, procs[pid]) for pid in order]


def rename_pids(line, pids):
    """Names the pids where PIDARG and PIDRET find them, and only there: a
    pid that equals a size or a count elsewhere on the line (write's 12 when
    the program is pid 12) stays a number."""
    def one(m):
        return m.group(1) + pids.get(m.group(2), m.group(2))
    line = re.sub(r"(si_pid=|^kill\(|^wait4\()(\d+)", one, line)
    return re.sub(r"^((?:set_tid_address|getpid|fork|vfork|clone|wait4)\(.*\) += )(\d+)$", one, line)


def normalise(procs):
    pids = {}

    def name(pid):
        return pids.setdefault(pid, "P%d" % (len(pids) + 1))

    for pid, lines in procs:
        if pid != "0":
            name(pid)
        for line in lines:
            m = PIDRET.match(line)
            if m:
                name(m.group(2))
            for m in PIDARG.finditer(line):
                name(m.group(1))
    out = []
    for pid, lines in procs:
        norm = []
        for line in lines:
            if EXECVE.match(line):
                line = "execve(...) = " + EXECVE.match(line).group(1)
            line = re.sub(r"0x[0-9a-f]+", "0xADDR", line)
            line = re.sub(r"si_uid=\d+", "si_uid=U", line)
            line = re.sub(r"si_(u|s)time=\d+", r"si_\1time=T", line)
            line = rename_pids(line, pids)
            norm.append(line)
        out.append((pids.get(pid, pid), norm))
    return out


def main():
    host, burrow = read_cases(sys.argv[1]), read_cases(sys.argv[2])
    failures = []
    for case in sorted(host):
        if case not in burrow:
            failures.append("%s: no lines from Burrow" % case)
            continue
        forked = case == "fork"
        want = normalise(per_process(host[case], forked))
        got = normalise(per_process(burrow[case], forked))
        if len(want) != len(got):
            failures.append("%s: %d processes on the host, %d on Burrow" % (case, len(want), len(got)))
            continue
        for (wp, wl), (gp, gl) in zip(want, got):
            for i in range(max(len(wl), len(gl))):
                w = wl[i] if i < len(wl) else "(nothing)"
                g = gl[i] if i < len(gl) else "(nothing)"
                if w != g:
                    failures.append("%s %s line %d:\n  host:   %s\n  burrow: %s" % (case, wp, i + 1, w, g))
                    break
    lines = sum(len(v) for v in host.values())
    if failures:
        print("STRACE COMPARE FAIL (%d cases differ)" % len(failures))
        for f in failures:
            print("  " + f)
        sys.exit(1)
    print("STRACE COMPARE PASS (%d cases, %d lines as on the host)" % (len(host), lines))


if __name__ == "__main__":
    main()
