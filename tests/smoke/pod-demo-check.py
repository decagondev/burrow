#!/usr/bin/env python3
"""pod-demo-check.py - make pod-demo-smoke's audit check (W41-S10, M41): the
stored log verifies (auditverify), and every container of the demo has
execve records (key pod-exec) under its own name in subj.jail, with the
program it ran: root's as uid 0, burrow's rootless ones as uid 1000 (the
kernel's id; ns_uid 0, root in its user namespace). Records outside a
container name none, and no record names a container the demo did not run.
Prints POD DEMO ok/MISS lines and POD DEMO PASS or FAIL.
Usage: pod-demo-check.py <auditverify> <log-dir>
Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S10), ADR-0019."""
import glob
import json
import os
import subprocess
import sys

verify, logdir = sys.argv[1], sys.argv[2]
out = subprocess.run([verify, os.path.join(logdir, "audit.log")], capture_output=True, text=True)
if out.returncode != 0:
    sys.exit("POD DEMO FAIL: auditverify: %s%s" % (out.stdout, out.stderr))
print("POD DEMO ok   " + out.stdout.strip())
# name: (uid, a program the container ran)
want = {"hello": (0, "sh"), "web": (0, "python3"), "client": (0, "sh"), "svcweb": (0, "httpd"),
        "rhello": (1000, "sh"), "rweb": (1000, "python3"), "rclient": (1000, "sh")}
seen = {}
podman_outside = 0
for path in sorted(glob.glob(os.path.join(logdir, "audit.log*"))):
    for line in open(path, errors="replace"):
        try:
            rec = json.loads(line)
        except ValueError:
            continue
        key = rec.get("key")
        if key != "pod-exec" and "pod-exec" not in (key if isinstance(key, list) else []):
            continue
        subj = rec.get("subj") or {}
        jail = subj.get("jail", "")
        argv = rec.get("argv") or [""]
        prog = os.path.basename(argv[0])
        if not jail:
            podman_outside += prog == "podman"
            continue
        seen.setdefault(jail, []).append((subj.get("uid"), prog, " ".join(argv)))
failed = False
for name, (uid, prog) in want.items():
    recs = seen.get(name, [])
    ok = any(u == uid and p == prog for u, p, _ in recs) and all(u == uid for u, _, _ in recs)
    failed |= not ok
    print("POD DEMO %s %s: %d records as uid %s, ran %s" % ("ok  " if ok else "MISS", name, len(recs),
          sorted(set(u for u, _, _ in recs)), sorted(set(p for _, p, _ in recs))))
stray = sorted(set(seen) - set(want))
if stray:
    failed = True
    print("POD DEMO MISS records name containers the demo did not run: %s" % stray)
if podman_outside == 0:
    failed = True
print("POD DEMO %s podman's own runs outside any container: %d" % ("ok  " if podman_outside else "MISS", podman_outside))
if failed:
    sys.exit("POD DEMO FAIL")
print("POD DEMO PASS (%d containers, each under its name in a verified log)" % len(want))
