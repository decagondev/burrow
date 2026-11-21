"""mkwheel.py - a pure-Python wheel for pip on Burrow (W29-S05, make python-net-smoke).

Writes <dir>/burrowhello-1.0-py3-none-any.whl by hand (zipfile and
hashlib, no setuptools, no network): a package `burrowhello` whose main()
prints "burrowhello <version> from <its file>" and a console script
`burrow-hello` that runs it, with METADATA, WHEEL, entry_points.txt and a
RECORD of every file's sha256, as the wheel format (PEP 427) asks. pip on
Burrow installs it from the host's http.server with --no-index
--find-links. Never writes outside <dir>.

Usage: python3 tests/smoke/mkwheel.py <dir>
"""
import base64
import hashlib
import os
import sys
import zipfile

NAME, VERSION = "burrowhello", "1.0"
INFO = f"{NAME}-{VERSION}.dist-info"
FILES = {
    f"{NAME}/__init__.py": f'''"""A package pip installed on Burrow from the host (W29-S05)."""
import sys

VERSION = "{VERSION}"


def main():
    print(f"{NAME} {{VERSION}} from {{__file__}}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
''',
    f"{INFO}/METADATA": f"Metadata-Version: 2.1\nName: {NAME}\nVersion: {VERSION}\n"
                        "Summary: a wheel the host makes for pip on Burrow\n",
    f"{INFO}/WHEEL": "Wheel-Version: 1.0\nGenerator: burrow-mkwheel\nRoot-Is-Purelib: true\nTag: py3-none-any\n",
    f"{INFO}/entry_points.txt": f"[console_scripts]\nburrow-hello = {NAME}:main\n",
}


def record_line(name, data):
    digest = base64.urlsafe_b64encode(hashlib.sha256(data).digest()).rstrip(b"=").decode()
    return f"{name},sha256={digest},{len(data)}\n"


def make(out_dir):
    path = os.path.join(out_dir, f"{NAME}-{VERSION}-py3-none-any.whl")
    record = ""
    with zipfile.ZipFile(path, "w", zipfile.ZIP_DEFLATED) as z:
        for name, text in FILES.items():
            data = text.encode()
            z.writestr(name, data)
            record += record_line(name, data)
        record += f"{INFO}/RECORD,,\n"
        z.writestr(f"{INFO}/RECORD", record)
    return path


if __name__ == "__main__":
    os.makedirs(sys.argv[1], exist_ok=True)
    print(make(sys.argv[1]))
