"""burrow_build.py - burrowext's build backend (W30-S05), in its own tree
(PEP 517 backend-path): pip calls build_wheel, which compiles burrowext.c
with sysconfig's CC, CFLAGS and CCSHARED, links it with LDSHARED (gcc on
Burrow, from /opt/gcc) and writes a wheel with its METADATA, WHEEL and
RECORD. It needs no package (setuptools is not on Burrow: the host's copy
is Debian's, patched for Debian's Python). Builds only in a temporary
directory and the wheel directory pip names.
Docs: docs/04-plan/waves/WAVE-30-gcc.md (S05).
"""
import base64
import hashlib
import os
import shlex
import subprocess
import sys
import sysconfig
import tempfile
import zipfile

NAME, VERSION = "burrowext", "1.0"
HERE = os.path.dirname(os.path.abspath(__file__))


def _tag():
    impl = f"cp{sys.version_info[0]}{sys.version_info[1]}"
    plat = sysconfig.get_platform().replace("-", "_").replace(".", "_")
    return f"{impl}-{impl}-{plat}"


def _run(cmd):
    print("burrow_build:", " ".join(cmd), flush=True)
    subprocess.run(cmd, check=True)


def _compile(out_dir):
    var = sysconfig.get_config_var
    cc = shlex.split(var("CC"))
    cflags = shlex.split(var("CFLAGS") or "") + shlex.split(var("CCSHARED") or "")
    obj = os.path.join(out_dir, NAME + ".o")
    so = os.path.join(out_dir, NAME + var("EXT_SUFFIX"))
    _run(cc + cflags + ["-O2", "-I" + sysconfig.get_path("include"), "-c", os.path.join(HERE, NAME + ".c"), "-o", obj])
    _run(shlex.split(var("LDSHARED")) + [obj, "-o", so])
    return so


def _record_line(arc, data):
    digest = base64.urlsafe_b64encode(hashlib.sha256(data).digest()).rstrip(b"=").decode()
    return f"{arc},sha256={digest},{len(data)}"


def get_requires_for_build_wheel(config_settings=None):
    return []


def build_wheel(wheel_directory, config_settings=None, metadata_directory=None):
    tag = _tag()
    dist = f"{NAME}-{VERSION}.dist-info"
    with tempfile.TemporaryDirectory() as tmp:
        so = _compile(tmp)
        files = {
            os.path.basename(so): open(so, "rb").read(),
            f"{dist}/METADATA": f"Metadata-Version: 2.1\nName: {NAME}\nVersion: {VERSION}\n"
                                f"Summary: A Python C extension built on Burrow\n".encode(),
            f"{dist}/WHEEL": f"Wheel-Version: 1.0\nGenerator: burrow_build\nRoot-Is-Purelib: false\nTag: {tag}\n".encode(),
        }
        record = [_record_line(a, d) for a, d in files.items()] + [f"{dist}/RECORD,,"]
        files[f"{dist}/RECORD"] = ("\n".join(record) + "\n").encode()
        whl = f"{NAME}-{VERSION}-{tag}.whl"
        with zipfile.ZipFile(os.path.join(wheel_directory, whl), "w", zipfile.ZIP_DEFLATED) as z:
            for arc, data in files.items():
                z.writestr(arc, data)
    return whl
