"""manpages.py - the manual on a root disk (W58-S01), for scripts/mkroot.py:
install(root, man) puts scripts/man.sh's mandoc and less in /bin, with man,
apropos and whatis as links to mandoc and makewhatis in /usr/sbin, and into
/usr/share/man the programs' own pages (man/pages, and man/programs of
scripts/man-brand.py) and Burrow's (docs/man), Burrow's winning; then the static makewhatis, run here, writes mandoc.db,
which apropos reads. A page that makewhatis complains about is an error, and so
is a program on the root that has no page and no reason in man_sources.py.
Never writes outside root.
Docs: docs/04-plan/waves/WAVE-58-manual.md (S01), docs/man/man7/burrow.7.
"""
import os
import re
import shutil
import subprocess
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from man_sources import NO_PAGE  # noqa: E402

REPO = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..')
BURROWS = os.path.join(REPO, 'docs', 'man')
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
    for src in (os.path.join(man, 'pages'), os.path.join(man, 'programs'), BURROWS):
        shutil.copytree(src, tree, dirs_exist_ok=True, ignore=not_pages)
    index(os.path.join(man, 'bin/makewhatis'), tree)
    lacking = without_page(root, names_in(tree))
    if lacking:
        sys.exit('manpages: no page for %s (make man-pages; a new program needs a page or a line in man_sources.py)' % ' '.join(lacking))


def without_page(root, pages):
    """The root's programs without a page or a reason; Burrow's own tests, whose sources lie in user/ itself, need none."""
    programs = {n for d in ('bin', 'sbin', 'usr/bin', 'usr/sbin') if os.path.isdir(os.path.join(root, d))
                for n in os.listdir(os.path.join(root, d))}
    user = os.path.join(REPO, 'user')
    tests = {os.path.splitext(n)[0] for n in os.listdir(user) if n.endswith(('.c', '.asm'))} | set(os.listdir(os.path.join(user, 'go')))
    return sorted(programs - pages - tests - set(NO_PAGE['root']))


def not_pages(folder, names):
    """What copytree leaves out: docs/man's notes beside the pages (README.md, linux-allowed.txt)."""
    return [n for n in names if not re.fullmatch(r'man[1-9]|.+\.[1-9]', n)]


def names_in(tree):
    """The names of the pages below tree."""
    return {f.rsplit('.', 1)[0] for _, _, fs in os.walk(tree) for f in fs if re.fullmatch(r'.+\.[1-9]', f)}


def index(makewhatis, tree, strict=True):
    """Write tree/mandoc.db; strict: what makewhatis says of a page is an error."""
    done = subprocess.run([os.path.abspath(makewhatis), tree], capture_output=True, text=True)
    if done.returncode or strict and done.stderr.strip():
        sys.exit('manpages: makewhatis: %s' % (done.stderr.strip() or done.returncode))
