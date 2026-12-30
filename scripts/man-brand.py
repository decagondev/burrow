#!/usr/bin/env python3
"""man-brand.py - the programs' own manual pages, onto the disk each program
is on (W58-S07, make man-pages). For every disk named (every build/*-root
there is, and `root` for build/man/programs, which manpages.py puts on a root
disk) it finds or makes the pages scripts/man_sources.py names, sets their
header and footer to Burrow's, adds BURROW NOTES where there is something to
say and a COLOPHON with where the page is from, and writes mandoc.db. A page
under the GNU Free Documentation License is not changed at all.
Stops at a program that has neither a page nor a line that says why not.
Never changes the words of a page, nor anything in the caches.
Docs: docs/04-plan/waves/WAVE-58-manual.md (S07), docs/06-guides/PORTING.md.

Usage: scripts/man-brand.py [--build build] [disk...]
"""
import argparse
import glob
import gzip
import os
import re
import shutil
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import man_made  # noqa: E402
import manpages  # noqa: E402
from man_sources import ALIASES, GFDL, NO_PAGE, NOTES, PLACES, SOURCES  # noqa: E402

CACHE = os.path.expanduser('~/.cache')
MARK = '.\\" Changed for Burrow: '
ROOT_PROGRAMS = {'bash', 'logrotate', 'slock', 'newuidmap', 'newgidmap'}  # besides busybox's


def version(tree):
    """'9.12' of the newest tree that matches, '' if there is none."""
    found = sorted(glob.glob(os.path.join(CACHE, tree))) if tree else []
    m = re.search(r'-v?(\d[\w.+-]*?)(-src)?$', found[-1]) if found else None
    return m.group(1) if m else ''


def words(line):
    """The arguments of a man(7) request, their quotes taken off."""
    return [m.group(1) if m.group(1) is not None else m.group(2) for m in re.finditer(r'"((?:[^"]|"")*)"|(\S+)', line)]


def escape(text):
    """Plain text as roff: a new line after each sentence."""
    return re.sub(r'\. (?=[A-Z])', '.\n', text.replace('\\', '\\e').replace('-', '\\-'))


def header(text, name):
    """text with .TH's or .Os's words about its origin gone, and how its sections begin."""
    if re.search(r'^\.Dd\b', text, re.M):
        text, n = re.subn(r'^\.Os\b.*$', '.Os', text, count=1, flags=re.M)
        return text if n else re.sub(r'^(\.Dt\b.*)$', r'\1\n.Os', text, count=1, flags=re.M), '.Sh %s\n'
    th = re.search(r'^\.\s*TH\s+(.*)$', text, re.M)
    if not th:
        raise ValueError('%s: neither .TH nor .Dd' % name)
    title, sec, date = (words(th.group(1)) + ['', ''])[:3]
    date = date if re.search(r'\d{4}', date) and 'http' not in date else ''
    return '%s.TH "%s" "%s" "%s" "Burrow"%s' % (text[:th.start()], title, sec, date, text[th.end():]), '.SH %s\n'


def brand(text, name, source, licence):
    """text with Burrow's header, footer, notes and colophon."""
    if licence == GFDL or text.startswith('.so ') or MARK in text:
        return text
    note = NOTES.get(name)
    text, section = header(text, name)
    changed = MARK + 'header, footer%s and COLOPHON (scripts/man-brand.py, W58-S07).\n' % (', BURROW NOTES' if note else '')
    first, rest = text.split('\n', 1)
    text = first + '\n' + changed + rest if first.startswith("'\\\"") else changed + text  # '\" t stays first
    text = text.rstrip('\n') + '\n'
    if note:
        text += section % 'BURROW NOTES' + escape(note) + '\n'
    return text + section % 'COLOPHON' + escape(
        "This page comes with %s (licence: %s). The text is its authors'; Burrow set the header and the footer%s."
        % (source, licence, ' and added BURROW NOTES' if note else '')) + '\n'


def read(path):
    with (gzip.open(path) if path.endswith('.gz') else open(path, 'rb')) as f:
        raw = f.read()
    try:
        return raw.decode('utf-8')
    except UnicodeDecodeError:
        return raw.decode('latin-1')


def page_name(path):
    """('xsel', '1') of xsel.1x, xsel.man and xsel.1.gz."""
    m = re.fullmatch(r'(.+)\.(?:([1-9])\w*|man)', re.sub(r'\.gz$', '', os.path.basename(path)))
    return m.group(1), m.group(2) or '1'


def find(pattern, build, tmp, programs):
    if pattern.startswith('!'):
        return getattr(man_made, pattern[1:])(CACHE, build, tmp, programs)
    base = build if pattern.startswith('BUILD/') else CACHE
    return sorted(glob.glob(os.path.join(base, pattern.replace('BUILD/', ''))))


def programs_in(root, disk):
    found = set()
    for d in PLACES.get(disk, (['bin'],))[0]:
        d = os.path.join(root, d)
        for n in os.listdir(d) if os.path.isdir(d) else []:
            p = os.path.join(d, n)
            if os.path.islink(p) or os.path.isfile(p) and os.access(p, os.X_OK) and not re.search(r'\.(so|dll|env|txt)\b', n):
                found.add(n)
    return found


def aliases(disk, programs, names):
    """{program: page} for programs that are another name of one with a page."""
    out, known = {}, ALIASES.get(disk, {})
    for prog in programs - set(names):
        to = known.get(prog) or re.sub(r'^x86_64-linux-musl-|-\d[\d.]+$|(?<=python)3(\.\d+)?$', '', prog)
        to = re.sub(r'-\d[\d.]+$', '', to)
        to = known.get(to, to)
        if to != prog and to in names:
            out[prog] = to
    return out


def fill(disk, build, out, programs, tmp):
    """Write the pages of disk into out; the names of those written."""
    done = {}
    for name, licence, tree, patterns, also in SOURCES.get(disk, []):
        source = ('%s %s' % (name, version(tree))).strip()
        for pattern in patterns:
            for path in find(pattern, build, tmp, programs):
                page, sec = page_name(path)
                if page not in programs and not (also and re.fullmatch(also, page)) or (page, sec) in done:
                    continue
                text = re.sub('__appmansuffix__', '1', read(path))
                text = re.sub(r'__xorgversion__|__vendorversion__', '"%s"' % source, text)
                done[page, sec] = brand(text, page, source, licence)
    names = {n: s for n, s in done}
    for prog, to in aliases(disk, programs, names).items():
        done[prog, names[to]] = '.so man%s/%s.%s\n' % (names[to], to, names[to])
    if ('gfdl', '7') not in done and any(re.search(r'GNU\\?s?0? Free\s+Documentation', t) for t in done.values()):
        sys.exit('man-brand: %s: pages under the GFDL without gfdl(7)' % disk)
    for (page, sec), text in done.items():
        os.makedirs(os.path.join(out, 'man' + sec), exist_ok=True)
        with open(os.path.join(out, 'man' + sec, '%s.%s' % (page, sec)), 'w', encoding='utf-8') as f:
            f.write(text)
    return {p for p, _ in done}


def one_disk(disk, build, own):
    """The pages of one disk; what is wrong."""
    tmp = os.path.join(build, 'man/made', disk)
    shutil.rmtree(tmp, ignore_errors=True)
    os.makedirs(tmp)
    if disk == 'root':
        out, programs = os.path.join(build, 'man/programs'), ROOT_PROGRAMS
    else:
        root = os.path.join(build, disk + '-root')
        out, programs = os.path.join(root, PLACES.get(disk, (0, 'share/man'))[1]), programs_in(root, disk)
    if disk != 'java':  # its pages are where they came from
        shutil.rmtree(out, ignore_errors=True)
    pages, bad = fill(disk, build, out, programs, tmp), []
    if disk != 'root':  # manpages.py looks at a root's programs
        bad += ['%s: %s has no page, and no line in man_sources.py says why' % (disk, p)
                for p in sorted(programs - pages - own - set(NO_PAGE[disk]))]
        bad += ['%s: %s has a page and a line that says it has none' % (disk, p) for p in sorted(pages & set(NO_PAGE[disk]))]
    os.makedirs(out, exist_ok=True)
    manpages.index(os.path.join(build, 'man/bin/makewhatis'), out, strict=False)
    size = sum(os.path.getsize(os.path.join(d, f)) for d, _, fs in os.walk(out) for f in fs)
    print('man-brand: %s: %d pages, %d KiB' % (disk, len(pages), size // 1024))
    return bad


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--build', default='build')
    ap.add_argument('disks', nargs='*')
    args = ap.parse_args()
    there = [d for d in NO_PAGE if d != 'root' and programs_in(os.path.join(args.build, d + '-root'), d)]
    own = manpages.names_in(manpages.BURROWS)
    bad = []
    for disk in args.disks or ['root'] + there:
        bad += one_disk(disk, args.build, own)
    if bad:
        sys.exit('\n'.join(['MAN PAGES FAIL'] + bad))
    print('MAN PAGES PASS')


if __name__ == '__main__':
    main()
