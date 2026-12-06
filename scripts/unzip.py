#!/usr/bin/env python3
# unzip.py - the part of Info-ZIP's unzip that jtreg's build calls (W45-S01):
# `unzip [-q] [-u] <zip> [member...] -d <dir>`, keeping each member's Unix
# mode (ant's bin/ant must stay executable), for hosts without unzip; set as
# UNZIP_CMD by scripts/jtreg.sh. Never writes outside <dir>: a member whose
# path leaves it is refused.
# Docs: docs/04-plan/waves/WAVE-45-java.md (S01).
import os
import sys
import zipfile


def main(argv):
    args = [a for a in argv if a not in ("-q", "-u", "-o")]
    if "-d" not in args:
        sys.exit("unzip.py: want -d <dir>")
    i = args.index("-d")
    dest = os.path.realpath(args[i + 1])
    rest = args[:i] + args[i + 2:]
    archive, members = rest[0], rest[1:]
    with zipfile.ZipFile(archive) as z:
        names = members or z.namelist()
        for name in names:
            info = z.getinfo(name)
            target = os.path.realpath(os.path.join(dest, name))
            if target != dest and not target.startswith(dest + os.sep):
                sys.exit(f"unzip.py: {name} leaves {dest}")
            z.extract(info, dest)
            mode = (info.external_attr >> 16) & 0o7777
            if mode and not info.is_dir():
                os.chmod(target, mode)


if __name__ == "__main__":
    main(sys.argv[1:])
