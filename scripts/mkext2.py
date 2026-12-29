#!/usr/bin/env python3
"""mkext2.py - an ext2 data disk from a tree (W30-S01: GCCDATA, the
toolchain's disk at /opt/gcc): mke2fs -d with the label given, then every
inode owned by root with its mode by content, as scripts/mkroot.py does for
the root disk (programs and scripts 0755, other files 0644, directories
0755), so the image is the same whoever builds it and wherever the tree
lived (WSL's /mnt/c keeps no modes). Symbolic links are kept, and names
that are not UTF-8 (an Amiga program's Latin-1, W40-S10) pass byte for byte. Never writes
outside a temporary directory and the output image.

With DATA_FS=ext4 in the environment the volume is ext4 (W57-S07).

With --keep-modes the tree's own modes stay (W46-S02: bash's tests, from a
tree in the Linux cache, run scripts that have no #! line); owners are
still root's.

Usage: scripts/mkext2.py [--keep-modes] <tree> <label> <out.img> <size>
Docs: docs/04-plan/waves/WAVE-30-gcc.md.
"""
import os
import subprocess
import sys
import tempfile

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import mkroot  # noqa: E402  (its tool() and debugfs_script())


def main():
    args = sys.argv[1:]
    keep_modes = args[:1] == ['--keep-modes']
    tree, label, out, size = args[1:5] if keep_modes else args[0:4]
    if os.path.exists(out):
        os.remove(out)
    subprocess.run([mkroot.tool('mke2fs'), '-q', '-F', '-t', mkroot.kind('DATA_FS'), '-L', label, '-E', 'root_owner=0:0',
                    '-d', tree, out, size], check=True)
    with tempfile.NamedTemporaryFile('w', suffix='.debugfs', delete=False, encoding='utf-8', errors='surrogateescape') as f:
        lines = mkroot.debugfs_script(tree).splitlines()
        f.write(''.join(l + '\n' for l in lines if not (keep_modes and ' mode ' in l)))
        script = f.name
    try:
        subprocess.run([mkroot.tool('debugfs'), '-w', '-f', script, out], check=True, capture_output=True)
    finally:
        os.remove(script)
    subprocess.run([mkroot.tool('e2fsck'), '-fn', out], check=True, capture_output=True)


if __name__ == '__main__':
    main()
