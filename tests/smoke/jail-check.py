#!/usr/bin/env python3
"""jail-check.py - make jail-demo-smoke's audit check (W39-S08): the stored
log verifies (auditverify), and the refusals jailescape met in the work
jail (mount, unshare, the clock, reboot: key jail-escape) are each
recorded with subj.jail "work"; no record of the demo outside a jail
carries a jail. Prints JAIL DEMO PASS or FAIL lines.
Usage: jail-check.py <auditverify> <log-dir>
Docs: docs/04-plan/waves/WAVE-39-jails.md (S08)."""
import glob
import json
import os
import subprocess
import sys

verify, logdir = sys.argv[1], sys.argv[2]
log = os.path.join(logdir, "audit.log")
out = subprocess.run([verify, log], capture_output=True, text=True)
if out.returncode != 0:
    sys.exit("JAIL DEMO FAIL: auditverify: %s%s" % (out.stdout, out.stderr))
print("JAIL DEMO ok   " + out.stdout.strip())
want = {"mount": 165, "unshare": 272, "clock_settime": 227, "reboot": 169}  # musl's settimeofday is clock_settime
seen = {}
for path in sorted(glob.glob(os.path.join(logdir, "audit.log*"))):
    for line in open(path, errors="replace"):
        try:
            rec = json.loads(line)
        except ValueError:
            continue
        key = rec.get("key")
        if key != "jail-escape" and "jail-escape" not in (key if isinstance(key, list) else []):
            continue
        jail = (rec.get("subj") or {}).get("jail", "")
        seen.setdefault(rec.get("syscall"), set()).add(jail)
failed = False
for name, nr in want.items():
    jails = seen.get(nr, set())
    ok = jails == {"work"}
    failed |= not ok
    print("JAIL DEMO %s %s (%d): recorded in jails %s" % ("ok  " if ok else "MISS", name, nr, sorted(jails) or "none"))
if failed:
    sys.exit("JAIL DEMO FAIL: a refusal unrecorded or not named by its jail")
print("JAIL DEMO PASS (every refusal recorded with its jail)")
