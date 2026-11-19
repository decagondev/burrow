"""census.py - what CPython asks of the system (W29-S01, S02).

Runs the parts of the standard library a Unix program leans on, one area at
a time (census_os.py and census_io.py hold them), and prints
`census: <area> ok` for each (or `census: <area> FAIL: ...` and goes on),
then `census: N of M areas ok`. The same script runs on the
host under strace (tests/regression/census-python.sh: which system calls)
and on Burrow (make python-smoke: do they behave). It never writes outside
a temporary directory it removes, and never needs the network: every socket
is on 127.0.0.1 or a Unix path. Docs: docs/04-plan/waves/WAVE-29-python.md.
"""
import os, sys, time, tempfile, shutil, traceback

import census_os, census_io

AREAS = census_os.AREAS + census_io.AREAS


def main():
    tmp_root = tempfile.mkdtemp(prefix="census-")
    passed = 0
    try:
        for fn in AREAS:
            tmp = tempfile.mkdtemp(dir=tmp_root)
            name = fn.__name__
            t0 = time.monotonic()
            try:
                fn(tmp)
                passed += 1
                print(f"census: {name} ok ({time.monotonic() - t0:.2f} s)", flush=True)
            except Exception as e:
                print(f"census: {name} FAIL: {type(e).__name__}: {e}", flush=True)
                traceback.print_exc(file=sys.stdout)
    finally:
        shutil.rmtree(tmp_root, ignore_errors=True)
    print(f"census: {passed} of {len(AREAS)} areas ok", flush=True)
    return 0 if passed == len(AREAS) else 1


if __name__ == "__main__":
    sys.exit(main())
