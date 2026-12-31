#!/usr/bin/env python3
"""checkcam.py CAMERA.log < BOOT.log - compares what /bin/cam says it got
with what webcam.py says it sent (make webcam-smoke, W60-S07): the format
and size, every different picture's CRC-32, both pictures seen, and the
pictures a second."""
import re
import sys

sent = {}
for line in open(sys.argv[1], encoding="utf-8"):
    m = re.match(r"webcam: sends (\d+x\d+) (\w+), .* sums (.*)", line)
    if m:
        sent[m[1], m[2]] = set(m[3].split())
bad, seen = 0, 0
for line in sys.stdin.buffer.read().decode("utf-8", "replace").splitlines():
    m = re.search(r"cam: (\d+) of (\d+x\d+) (\w+), ([\d.]+) a second, (\d+) missed, sums (.*)", line)
    if not m:
        continue
    seen += 1
    got, rate = set(m[6].split()), float(m[4])
    ok = got == sent.get((m[2], m[3])) and 25 <= rate <= 31
    print(f"checkcam: {'ok' if ok else 'FAIL'} {m[1]} of {m[2]} {m[3]}, {rate} a second, {m[5]} missed, "
          f"{len(got)} different, {len(got - sent.get((m[2], m[3]), set()))} not sent")
    bad += not ok
if bad or seen < 3:
    sys.exit(f"checkcam: FAIL {bad} bad of {seen}")
