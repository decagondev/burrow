#!/usr/bin/env python3
"""t-compare.py - git's own tests on Burrow against the host's (W34-S02).

Reads tests/git/run-t.sh's output from the host and from Burrow: one TAP
line per case prefixed by its file ("t0001-init.sh ok 3 - name", "... not
ok 4 - name", a skipped case "ok 5 # skip ..."), and a "gt: <file> exit <n>"
line per file. Every case that passes on the host (not skipped) must pass
on Burrow, unless tests/git/t-skips.txt names its file ("t5601-clone.sh")
or the case ("t5601-clone.sh 12") with a reason after a '#'. A case the
host skips is not compared; a file with no lines on Burrow (it timed out
before any case) fails unless listed. Names in t-skips.txt that pass again
are reported, not failed.

Usage: tests/git/t-compare.py <host.out> <burrow.out> <t-skips.txt>
Docs: docs/04-plan/waves/WAVE-34-dev-tools.md.
"""
import re
import sys

CASE = re.compile(r"^(t\d{4}-\S+\.sh) (ok|not ok) (\d+)( - .*)?$")


def results(path):
    cases, files = {}, {}
    for raw in open(path, errors="replace"):
        line = raw.replace("\r", "").rstrip("\n")
        m = CASE.match(line)
        if m:
            name, verdict, num, rest = m.group(1), m.group(2), int(m.group(3)), m.group(4) or ""
            if "# skip" in rest or "# SKIP" in rest:
                verdict = "skip"
            elif "# TODO" in rest:
                verdict = "todo"
            cases[(name, num)] = (verdict, rest[3:])
        elif line.startswith("gt: t") and " exit " in line:
            f, code = line[4:].split(" exit ", 1)
            files[f] = code
    return cases, files


def skips(path):
    named = set()
    for raw in open(path):
        words = raw.split("#")[0].split()
        if words:
            named.add(tuple(words[:2]) if len(words) > 1 else (words[0],))
    return named


def main():
    host, host_files = results(sys.argv[1])
    burrow, burrow_files = results(sys.argv[2])
    named = skips(sys.argv[3])
    if not host_files:
        print("GIT TESTS COMPARE FAIL: no host results in %s" % sys.argv[1])
        return 1
    bad, excused, passed, used = [], 0, 0, set()
    for (f, n), (verdict, title) in sorted(host.items()):
        if verdict != "ok":
            continue
        got = burrow.get((f, n), ("missing", ""))[0]
        if got == "ok":
            passed += 1
            continue
        key = next((k for k in ((f, str(n)), (f,)) if k in named), None)
        if key:
            excused += 1
            used.add(key)
            continue
        bad.append("%s %d (%s on Burrow): %s" % (f, n, got, title))
    for key in sorted(named - used):
        print("git tests: %s is in t-skips.txt but passes on Burrow" % " ".join(key))
    print("git tests: %d host passes, %d pass on Burrow, %d named in t-skips.txt, %d differ (%d files on the host, %d on Burrow)"
          % (passed + excused + len(bad), passed, excused, len(bad), len(host_files), len(burrow_files)))
    for line in bad[:60]:
        print("  " + line)
    if bad:
        print("GIT TESTS COMPARE FAIL")
        return 1
    print("GIT TESTS COMPARE PASS")
    return 0


if __name__ == "__main__":
    sys.exit(main())
