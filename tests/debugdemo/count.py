"""count.py - strace -c on Burrow beside the host's (W35-S07, the M35 demo).

Reads the summary table strace -c wrote on the host (a file) and the same
table from Burrow's serial log, whose lines the keys file printed with a
"dc: " prefix, for the fixed buggy.c built the same way on both. Wants the
same system calls with the same counts and errors, but for futex, whose
count depends on whether main reached pthread_join before a worker ended.
Prints one "DEBUG COUNT PASS/FAIL" line. Never changes either input.
Docs: docs/04-plan/waves/WAVE-35-debugging.md (S07).

Usage: python3 tests/debugdemo/count.py <host-table> <burrow-serial-log>
"""
import re
import sys

VARIES = {"futex"}
ROW = re.compile(r"^\s*[\d.]+\s+[\d.]+\s+\d+\s+(\d+)\s+(?:(\d+)\s+)?([a-z_0-9]+)\s*$")


def table(path, prefix):
    rows = {}
    for raw in open(path, errors="replace"):
        line = raw.rstrip("\r\n")
        if prefix:
            if not line.startswith(prefix):
                continue
            line = line[len(prefix):]
        m = ROW.match(line)
        if m and m.group(3) != "total" and m.group(3) not in VARIES:
            rows[m.group(3)] = (int(m.group(1)), int(m.group(2) or 0))
    return rows


def main():
    host, burrow = table(sys.argv[1], ""), table(sys.argv[2], "dc: ")
    if not host:
        print("DEBUG COUNT FAIL: no table from the host")
        return 1
    if host != burrow:
        print("DEBUG COUNT FAIL: strace -c differs (calls/errors)")
        for name in sorted(set(host) | set(burrow)):
            if host.get(name) != burrow.get(name):
                print("  %-16s host %s burrow %s" % (name, host.get(name), burrow.get(name)))
        return 1
    print("DEBUG COUNT PASS (%d system calls counted as on the host: %s)" % (len(host), " ".join(sorted(host))))
    return 0


if __name__ == "__main__":
    sys.exit(main())
