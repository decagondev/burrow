#!/usr/bin/env python3
"""compare.py - W42-S06: are Burrow's lsblk, blkid and findmnt right?

Reads the lines tests/utillinux/check.sh wrote on Burrow and checks them
against the disks' images on the host: each disk's and partition's size
(the image's, and sfdisk's table), its number (Linux's: IDE 3 with 64 a
disk, virtio 253 with 16), every key blkid -p prints (the same static blkid
run here on the image, at the partition's offset), what lsblk -f names
(type, label, UUID, mount point) and findmnt's source and type for each
mount. The host's own lsblk cannot see the images without root (no loop
devices); its blkid reads them directly. Exit 1 on any difference.

Usage: compare.py <burrow-out> <blkid> --disk NAME=IMAGE ... --mount POINT=NAME:KIND ...
"""
import argparse
import json
import os
import re
import subprocess
import sys

PAIR = re.compile(r'([A-Z_:]+)="([^"]*)"')


def parse(path):
    rows = {}
    with open(path, encoding="utf-8", errors="replace") as f:
        for line in f:
            kind, _, rest = line.rstrip("\n").partition(": ")
            rows.setdefault(kind, []).append(rest)
    return rows


def number(name, part):
    base = name.rstrip("0123456789")
    if base.startswith("hd"):
        i = ord(base[2]) - ord("a")
        return "%d:%d" % ((3, 22)[i // 2], (i % 2) * 64 + part)
    if base.startswith("vd"):
        return "253:%d" % ((ord(base[2]) - ord("a")) * 16 + part)
    raise SystemExit("compare: no number rule for " + name)


def partitions(image):
    """sfdisk's table: [(number, start sector, sectors, entry keys)], [] for
    none. The entry keys are what blkid adds for a partition it finds in its
    disk through /sys (PART_ENTRY_*), which a probe of the image at an
    offset cannot: they come from the table itself."""
    r = subprocess.run(["sfdisk", "-J", image], capture_output=True, text=True)
    if r.returncode != 0:
        return []
    t = json.loads(r.stdout)["partitiontable"]
    out = []
    for p in t.get("partitions", []):
        n = int(re.search(r"(\d+)$", p["node"]).group(1))
        keys = {"PART_ENTRY_SCHEME": t["label"], "PART_ENTRY_NUMBER": str(n),
                "PART_ENTRY_OFFSET": str(p["start"]), "PART_ENTRY_SIZE": str(p["size"])}
        if t["label"] == "dos":
            keys["PART_ENTRY_UUID"] = "%s-%02x" % (t["id"][2:], n)
            keys["PART_ENTRY_TYPE"] = "0x" + p["type"]
        out.append((n, p["start"], p["size"], keys))
    return out


def probe(blkid, image, start=0, size=0):
    cmd = [blkid, "-p", "-o", "export"]
    if size:
        cmd += ["--offset", str(start * 512), "--size", str(size * 512)]
    r = subprocess.run(cmd + [image], capture_output=True, text=True)
    return {k: v for k, _, v in (l.partition("=") for l in r.stdout.splitlines()) if k and k != "DEVNAME"}


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("out")
    ap.add_argument("blkid")
    ap.add_argument("--disk", action="append", default=[])
    ap.add_argument("--mount", action="append", default=[])
    a = ap.parse_args()
    rows = parse(a.out)
    bad = []

    want = {}  # name -> (MAJ:MIN, size bytes, TYPE, blkid keys)
    for spec in a.disk:
        name, image = spec.split("=", 1)
        want[name] = (number(name, 0), os.path.getsize(image), "disk", probe(a.blkid, image))
        for n, start, size, entry in partitions(image):
            pn = name + str(n)
            keys = probe(a.blkid, image, start, size)
            keys.update(entry, PART_ENTRY_DISK=number(name, 0))
            want[pn] = (number(name, n), size * 512, "part", keys)

    lsblk = {d["NAME"]: d for d in (dict(PAIR.findall(r)) for r in rows.get("lsblk", []))}
    for name, (num, size, typ, _) in want.items():
        got = lsblk.get(name)
        if got is None:
            bad.append("lsblk lists no %s" % name)
            continue
        exp = {"MAJ:MIN": num, "SIZE": str(size), "TYPE": typ, "RM": "0", "RO": "0"}
        for k, v in exp.items():
            g = got.get(k, got.get(k.replace(":", "_")))
            if g != v:
                bad.append("lsblk %s %s = %r, want %r" % (name, k, g, v))
    for name in lsblk:
        if name not in want:
            bad.append("lsblk lists %s, which is no disk given" % name)

    blkid = {}
    for r in rows.get("blkid", []):
        name, _, kv = r.partition(" ")
        k, _, v = kv.partition("=")
        blkid.setdefault(name, {})[k] = v
    for name, (_, _, _, keys) in want.items():
        if blkid.get(name, {}) != keys:
            bad.append("blkid -p %s = %s, want %s" % (name, blkid.get(name, {}), keys))

    mounts = {}
    for spec in a.mount:
        point, _, rest = spec.partition("=")
        dev, _, kind = rest.partition(":")
        mounts[dev] = (point, kind)
    lsblkf = {d["NAME"]: d for d in (dict(PAIR.findall(r)) for r in rows.get("lsblkf", []))}
    for name, (_, _, _, keys) in want.items():
        got = lsblkf.get(name, {})
        exp = {"FSTYPE": keys.get("TYPE", ""), "LABEL": keys.get("LABEL", ""), "UUID": keys.get("UUID", ""),
               "MOUNTPOINT": mounts.get(name, ("", ""))[0]}
        for k, v in exp.items():
            if got.get(k) != v:
                bad.append("lsblk -f %s %s = %r, want %r" % (name, k, got.get(k), v))

    findmnt = {d.get("TARGET"): d for d in (dict(PAIR.findall(r)) for r in rows.get("findmnt", []))}
    for dev, (point, kind) in mounts.items():
        got = findmnt.get(point)
        if got is None or got.get("SOURCE") != "/dev/" + dev or got.get("FSTYPE") != kind:
            bad.append("findmnt %s = %s, want /dev/%s %s" % (point, got, dev, kind))

    all_types = " ".join(rows.get("blkid-all", []))
    for name, (_, _, _, keys) in want.items():
        if keys.get("TYPE") and 'TYPE="%s"' % keys["TYPE"] not in all_types:
            bad.append("blkid lists no %s of type %s" % (name, keys["TYPE"]))
    if rows.get("amiberry") != ["rc=1"] or any("not found" in l for r in rows.values() for l in r):
        bad.append("Amiberry's probe: %s" % rows.get("amiberry"))

    for b in bad:
        print("UTIL-LINUX COMPARE FAIL: " + b)
    if bad:
        return 1
    print("UTIL-LINUX COMPARE PASS (%d disks and partitions: sizes, numbers, blkid, labels, mounts)" % len(want))
    return 0


if __name__ == "__main__":
    sys.exit(main())
