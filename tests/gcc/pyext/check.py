"""check.py - the dynamic python3 and burrowext (W30-S05): prints one
"pydyn: ..." line per result, the same on the host and on Burrow
(tests/gcc/compare.py). Shared modules from lib-dynload (zlib, json's
speedups, sqlite3, ssl, hashlib) load through dlopen; burrowext, which pip
built through its own backend, is imported and exercised.
Docs: docs/04-plan/waves/WAVE-30-gcc.md (S05).
"""
import hashlib
import json
import os
import sqlite3
import ssl
import sys
import sysconfig
import zlib

import _hashlib
import _json
import _sqlite3
import _ssl

dynload = os.path.basename(os.path.dirname(zlib.__file__))
print(f"pydyn: zlib from {dynload} {os.path.basename(zlib.__file__)}")
shared = [m.__name__ for m in (zlib, _json, _sqlite3, _ssl, _hashlib) if m.__file__.endswith(".so")]
print(f"pydyn: shared modules {' '.join(shared)} load")
print(f"pydyn: crc32 {zlib.crc32(b'burrow'):08x} sha256 {hashlib.sha256(b'burrow').hexdigest()[:16]}")
db = sqlite3.connect(":memory:")
db.execute("create table t(x)")
db.executemany("insert into t values (?)", [(i,) for i in range(100)])
print(f"pydyn: sqlite sum {db.execute('select sum(x) from t').fetchone()[0]} json {json.dumps({'a': [1, 2]})}")
print(f"pydyn: ssl {ssl.OPENSSL_VERSION.split()[0]} {ssl.OPENSSL_VERSION.split()[1]}")
print(f"pydyn: sysconfig CC {sysconfig.get_config_var('CC').split()[0]} EXT_SUFFIX {sysconfig.get_config_var('EXT_SUFFIX')}")

import burrowext

c = burrowext.Counter()
c.add()
try:
    burrowext.fib(-1)
    err = "none"
except ValueError as e:
    err = str(e)
print(f"pydyn: burrowext {os.path.basename(burrowext.__file__)} built_on {burrowext.built_on}")
print(f"pydyn: burrowext fnv1a {burrowext.fnv1a(b'burrow'):08x} fib {burrowext.fib(90)} "
      f"apply {burrowext.apply(lambda x: x * x, range(5))} counter {c.add(41)} error '{err}'")
print(f"pydyn: python {sys.version_info[0]}.{sys.version_info[1]} done")
