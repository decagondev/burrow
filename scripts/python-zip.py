"""python-zip.py - the standard library as one zip (W29-S02, PIT-112).

Run by scripts/python-cpython.sh with the build Python. Packs
<lib>/python3.14 into <lib>/python314.zip, stored (no compression: an
import reads its member at once), each module as its source and an
unchecked-hash .pyc beside it (zipimport takes the .pyc and never compares
times; tracebacks and inspect still find the source), then removes the tree
but lib-dynload (the exec_prefix landmark), site-packages (where pip and
venv put packages) and the two packages that need real files (UNZIPPED).
On Burrow every import is then a lookup in one open file's index instead
of stats and opens along the tree: python3 -c pass went from 3.5 s to
2.5 s on TCG. Never writes outside <lib>.
Docs: docs/04-plan/waves/WAVE-29-python.md.

Usage: python3.14 scripts/python-zip.py <prefix>/lib
"""
import os
import py_compile
import shutil
import sys
import tempfile
import zipfile

# Left as directories (W29-S05): lib-dynload and site-packages as above;
# ensurepip, whose bundled pip wheel importlib.resources would hand out of a
# zip under a temporary name pip cannot parse ("tmpXXXXpip-26.2.2-...whl":
# "No matching distribution found for pip"); venv, which walks its scripts/
# directory with os.walk and so wrote no activate scripts from a zip.
KEPT = ("lib-dynload", "site-packages")
UNZIPPED = ("ensurepip", "venv")


def pack(lib):
    tree = os.path.join(lib, "python3.14")
    out = os.path.join(lib, "python314.zip")
    modules = 0
    with tempfile.TemporaryDirectory() as tmp, zipfile.ZipFile(out, "w", zipfile.ZIP_STORED) as z:
        for d, dirs, files in os.walk(tree):
            dirs[:] = sorted(x for x in dirs if x != "__pycache__" and not (d == tree and x in KEPT + UNZIPPED))
            for f in sorted(files):
                path = os.path.join(d, f)
                rel = os.path.relpath(path, tree)
                if f.endswith(".pyc"):
                    continue
                z.write(path, rel)
                if f.endswith(".py"):
                    pyc = os.path.join(tmp, "m.pyc")
                    py_compile.compile(path, cfile=pyc, dfile=os.path.join("/opt/python/lib/python314.zip", rel),
                                       doraise=True, invalidation_mode=py_compile.PycInvalidationMode.UNCHECKED_HASH)
                    z.write(pyc, rel + "c")
                    modules += 1
    for name in os.listdir(tree):
        if name not in KEPT + UNZIPPED:
            p = os.path.join(tree, name)
            shutil.rmtree(p) if os.path.isdir(p) else os.remove(p)
    for name in KEPT:
        os.makedirs(os.path.join(tree, name), exist_ok=True)
    return modules, os.path.getsize(out)


if __name__ == "__main__":
    n, size = pack(sys.argv[1])
    print(f"python: {n} modules in python314.zip ({size >> 20} MiB)")
