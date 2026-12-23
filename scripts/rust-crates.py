#!/usr/bin/env python3
"""rust-crates.py - the crates a Cargo.lock pins, from crates.io (W54-S03).

Downloads each registry package a lock file names once into the cache
(<cache>/crates/<name>/<version>.crate and its index line) and checks it
against the lock's own checksum every time. From them it makes, without
cargo and without the network once they are cached:

  registry <out>  a sparse registry: index/ (one file per crate, only the
                  pinned versions) and crates/, which
                  tests/smoke/crate-registry.py serves;
  vendor <out>    a vendored folder as `cargo vendor` lays it out
                  (<name>-<version>/ with its .cargo-checksum.json).

Files already in <out> are written over, never removed. Never writes
outside <cache> and <out>.

Usage: scripts/rust-crates.py registry|vendor <out-dir> <Cargo.lock>...
Docs: docs/04-plan/waves/WAVE-54-rust.md (S03, S04).
"""
import hashlib
import json
import os
import sys
import tarfile
import tomllib
import urllib.request

CACHE = os.environ.get("RUST_CACHE", os.path.expanduser("~/.cache/burrow-rust"))
CRATES_IO = "registry+https://github.com/rust-lang/crates.io-index"
AGENT = {"User-Agent": "crate-mirror/1"}   # crates.io refuses requests with none


def get(url):
    with urllib.request.urlopen(urllib.request.Request(url, headers=AGENT), timeout=60) as r:
        return r.read()


def write(path, data):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path + ".part", "wb") as f:
        f.write(data)
    os.replace(path + ".part", path)


def index_path(name):
    """Where the sparse index keeps a crate (cargo's registry-index layout)."""
    n = name.lower()
    if len(n) <= 2:
        return "%d/%s" % (len(n), n)
    if len(n) == 3:
        return "3/%s/%s" % (n[0], n)
    return "%s/%s/%s" % (n[:2], n[2:4], n)


def pinned(lock):
    with open(lock, "rb") as f:
        for p in tomllib.load(f)["package"]:
            if p.get("source") == CRATES_IO:
                yield p["name"], p["version"], p["checksum"]


def fetch(name, version, checksum):
    """The crate's bytes and its index line, from the cache or crates.io."""
    base = os.path.join(CACHE, "crates", name, version)
    if not os.path.exists(base + ".crate"):
        write(base + ".crate", get("https://static.crates.io/crates/%s/%s-%s.crate" % (name, name, version)))
    with open(base + ".crate", "rb") as f:
        data = f.read()
    if hashlib.sha256(data).hexdigest() != checksum:
        sys.exit("rust-crates: %s.crate does not match Cargo.lock's checksum" % base)
    if not os.path.exists(base + ".json"):
        for line in get("https://index.crates.io/" + index_path(name)).splitlines():
            if json.loads(line)["vers"] == version:
                write(base + ".json", line + b"\n")
                break
        else:
            sys.exit("rust-crates: %s %s is not in the index" % (name, version))
    with open(base + ".json", "rb") as f:
        line = f.read()
    if json.loads(line)["cksum"] != checksum:
        sys.exit("rust-crates: the index and Cargo.lock disagree about %s %s" % (name, version))
    return data, line, base + ".crate"


def registry(out, crates):
    lines = {}
    for (name, version), (data, line, _) in crates.items():
        write(os.path.join(out, "crates", name, version, "download"), data)
        lines.setdefault(name, []).append(line)
    for name, l in lines.items():
        write(os.path.join(out, "index", index_path(name)), b"".join(l))


def vendor(out, crates):
    for (name, version), (_, line, path) in crates.items():
        with tarfile.open(path) as t:
            t.extractall(out, filter="data")
        write(os.path.join(out, "%s-%s" % (name, version), ".cargo-checksum.json"),
              json.dumps({"files": {}, "package": json.loads(line)["cksum"]}).encode())


def main():
    if len(sys.argv) < 4 or sys.argv[1] not in ("registry", "vendor"):
        sys.exit(__doc__)
    how, out = sys.argv[1], sys.argv[2]
    crates = {}
    for lock in sys.argv[3:]:
        for name, version, checksum in pinned(lock):
            crates[name, version] = fetch(name, version, checksum)
    {"registry": registry, "vendor": vendor}[how](out, crates)
    print("rust-crates: %d crates, each its lock's checksum, in %s" % (len(crates), out))


if __name__ == "__main__":
    main()
