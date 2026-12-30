"""manpages.py - the manual on a root disk (W58-S01), for scripts/mkroot.py:
install(root, man) puts scripts/man.sh's mandoc and less in /bin, with man,
apropos and whatis as links to mandoc and makewhatis in /usr/sbin, and into
/usr/share/man the programs' own pages (man/pages) and Burrow's (docs/man),
Burrow's winning; then the static makewhatis, run here, writes mandoc.db,
which apropos reads. A page that makewhatis complains about is an error.
Never writes outside root.
Docs: docs/04-plan/waves/WAVE-58-manual.md (S01), docs/man/man7/burrow.7.
"""
import os
import re
import shutil
import subprocess
import sys

BURROWS = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', 'docs', 'man')
LINKS = {'bin/man': 'mandoc', 'bin/apropos': 'mandoc', 'bin/whatis': 'mandoc',
         'usr/sbin/makewhatis': '../../bin/mandoc'}


def install(root, man):
    for name in ('mandoc', 'less'):
        shutil.copy(os.path.join(man, 'bin', name), os.path.join(root, 'bin', name))
    os.makedirs(os.path.join(root, 'usr/sbin'), exist_ok=True)
    for link, to in LINKS.items():
        path = os.path.join(root, link)
        if os.path.lexists(path):
            sys.exit('manpages: %s is on the root already' % link)
        os.symlink(to, path)
    tree = os.path.join(root, 'usr/share/man')
    for src in (os.path.join(man, 'pages'), BURROWS):
        shutil.copytree(src, tree, dirs_exist_ok=True, ignore=not_pages)
    index(os.path.join(man, 'bin/makewhatis'), tree)


def not_pages(folder, names):
    """What copytree leaves out: docs/man's notes beside the pages (README.md, PENDING)."""
    return [n for n in names if not re.fullmatch(r'man[1-9]|.+\.[1-9]', n)]


def index(makewhatis, tree):
    """Write tree/mandoc.db."""
    done = subprocess.run([os.path.abspath(makewhatis), tree], capture_output=True, text=True)
    if done.returncode or done.stderr.strip():
        sys.exit('manpages: makewhatis: %s' % (done.stderr.strip() or done.returncode))
