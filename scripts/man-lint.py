#!/usr/bin/env python3
"""man-lint.py - Burrow's pages keep their form (W58-S02, make man-lint):
.Dt names the file, .Os stands alone (mandoc writes Burrow), a one-line .Nd,
no TODO; section 2 has its sections and ends with the wave the call came in;
.Xr leads to a page we have; and "Linux"
stands only under STANDARDS, where a page says how it differs, or where
docs/man/linux-allowed.txt gives a reason. Since W58-S06, with Burrow's
source beside the pages, each device, karg, console command, setting of svc's
files and program of Burrow's own that the source has is in a page. With scripts/man.sh's mandoc
built, mandoc's own lint is asked as well. That every call has a page is
kernel/proc's TestManualHasEveryCall. Never changes a page.

Usage: scripts/man-lint.py [--mandoc build/man/bin/mandoc] [--pages build/man/pages] [docs/man]
Exit 1 with a line for each problem. Docs: docs/man/README.md.
"""
import glob
import os
import re
import subprocess
import sys

SECTIONS2 = ['NAME', 'SYNOPSIS', 'DESCRIPTION', 'RETURN VALUES', 'SEE ALSO', 'STANDARDS', 'HISTORY']
# mandoc's complaints that do not apply: it looks for other pages, and for an OS, on the host
NOT_OURS = ('referenced manual not found', 'outdated mandoc.db', 'operating system explicitly', 'RCS id')


def allowed(top):
    """[(page, text, reason)] of linux-allowed.txt."""
    out, path = [], os.path.join(top, 'linux-allowed.txt')
    if os.path.exists(path):
        with open(path, encoding='utf-8') as f:
            for line in f:
                if line.strip() and not line.startswith('#'):
                    out.append(tuple(p.strip() for p in line.split('|', 2)))
    return out


def names_of(path):
    """The names a page answers to: its file's and its .Nm lines' in NAME."""
    base = os.path.basename(path)
    out = {base.rsplit('.', 1)[0]}
    with open(path, encoding='utf-8', errors='replace') as f:
        head = f.read().split('\n.Sh SYNOPSIS')[0]
    out.update(m.split()[0] for m in re.findall(r'^\.Nm (.+)$', head, re.M))
    return {(n, base.rsplit('.', 1)[1]) for n in out}


def check(path, known, allow, used):
    rel = path.replace(os.sep, '/').split('man/', 1)[1]
    name, sec = os.path.basename(path).rsplit('.', 1)
    with open(path, encoding='utf-8') as f:
        lines = f.read().split('\n')
    bad, section, sections = [], '', []
    if '.Dt %s %s' % (name.upper(), sec) not in lines:
        bad.append((1, '.Dt is not "%s %s"' % (name.upper(), sec)))
    if '.Os' not in lines:
        bad.append((1, 'no bare .Os'))
    if sum(line.startswith('.Nd ') for line in lines) != 1:
        bad.append((1, 'wants one .Nd'))
    for no, line in enumerate(lines, 1):
        if line.startswith('.\\"'):
            continue
        if line.startswith('.Sh '):
            section = line[4:]
            sections.append(section)
        if 'TODO' in line:
            bad.append((no, 'TODO'))
        for to, s in re.findall(r'\bXr (\S+) (\d)', line):
            if (to, s) not in known:
                bad.append((no, 'no page %s(%s)' % (to, s)))
        if 'Linux' in line and section != 'STANDARDS':
            why = [a for a in allow if a[0] == rel and a[1] in line]
            used.update(why)
            if not why:
                bad.append((no, '"Linux" outside STANDARDS and not in linux-allowed.txt: ' + line))
    if sec == '2':
        bad += [(1, 'no section ' + s) for s in SECTIONS2 if s not in sections]
        if not re.search(r'^In Burrow since W\d+', '\n'.join(lines), re.M):
            bad.append((1, 'HISTORY does not say "In Burrow since W.."'))
    return ['%s:%d: %s' % (rel, no, what) for no, what in bad]


# where the source says a name, and the page that has to have it: files, a pattern, what the page says
TOLD = [
    ('device', ['kernel/cmd/kernel/*.go', 'kernel/drivers/*/*.go'], r'Dev\.Register\("([^"]+)"|\bdev\.Register\("([^"]+)"', 'man4/*.4', '/dev/%s'),
    ('karg', ['kernel/cmd/kernel/*.go'], r'hasKarg\("([^"]+)"|\(a, "([a-z_]+=)"|\ba == "([^"]+)"|case "([a-z]+=[a-z]+)":', 'man7/kargs.7', '%s'),
    ('karg', ['nucleus/irq.c'], r'kargs "([a-z]+=[a-z]+)"', 'man7/kargs.7', '%s'),
    ('console command', ['kernel/cmd/kernel/commands.go'], r'Command\{Name: "([a-z]+)"', 'man8/console.8', '%s'),
    ('console command', ['kernel/console/filecmds.go'], r'^\t\t\{"([a-z]+)", "', 'man8/console.8', '%s'),
    ('setting', ['user/go/root/svc/conf.go'], r'^\tcase "([a-z_]+)":$', 'man5/svc.conf.5', '%s'),
    ('setting', ['user/go/root/auditshipd/main.go'], r'^\t\tcase "([a-z_]+)":$', 'man5/auditshipd.conf.5', '%s'),
    ('setting', ['kernel/netstack/config.go'], r'^\tcase "([a-z_]+)":$', 'man5/net.conf.5', '%s'),
]
# Burrow's own programs on a root or a program disk, besides the folders of user/go/root and user/root/bin
OWN = ('auditctl', 'burrow-oci-enter', 'burrowfetch', 'burrow-apk', 'printing', 'remote-desktop', 'rec', 'tone', 'cam')


def told(top, known):
    """What the source beside the pages has and no page tells of."""
    src = os.path.join(top, '..', '..')
    if not os.path.isdir(os.path.join(src, 'kernel')):
        return []
    bad = []
    for what, files, pattern, pages, says in TOLD:
        text, names = '', set()
        for p in glob.glob(os.path.join(top, pages)):
            with open(p, encoding='utf-8') as f:
                text += re.sub(r'\s+Ns\s+|\\&', '', f.read()) + '\n'
        for g in files:
            for p in glob.glob(os.path.join(src, g)):
                if not p.endswith('_test.go'):
                    with open(p, encoding='utf-8') as f:
                        names.update(''.join(m.groups('')) for m in re.finditer(pattern, f.read(), re.M))
        if not names:
            bad.append('%s: no %s found: has the source moved? (TOLD in man-lint.py)' % (files[0], what))
        bad += ['%s: no word of the %s %s' % (pages, what, says % n) for n in sorted(names)
                if not re.search(r'(?<![\w/])%s(?!\w)' % re.escape(says % n) if not n.endswith('=') else re.escape(n), text)]
    own = set(OWN) | set(os.listdir(os.path.join(src, 'user/go/root'))) | set(os.listdir(os.path.join(src, 'user/root/bin')))
    bad += ["no page for Burrow's own program %s" % n for n in sorted(own) if not {(n, '1'), (n, '8')} & known]
    return bad


def mandoc_lint(mandoc, pages):
    out = subprocess.run([mandoc, '-T', 'lint', '-W', 'style'] + pages, capture_output=True, text=True).stdout
    return [line for line in out.split('\n') if line and not any(n in line for n in NOT_OURS)]


def main():
    args, opts = sys.argv[1:], {'--mandoc': '', '--pages': ''}
    while args[:1] and args[0] in opts:
        opts[args[0]], args = args[1], args[2:]
    top = args[0] if args else 'docs/man'
    pages = sorted(glob.glob(os.path.join(top, 'man[1-9]', '*.[1-9]')))
    known = set()
    for p in pages + glob.glob(os.path.join(opts['--pages'] or '/nowhere', 'man*', '*')):
        known |= names_of(p)
    if not opts['--pages'] or not os.path.isdir(opts['--pages']):  # mandoc's and less's, not built here
        known |= {(n, '1') for n in ('man', 'apropos', 'whatis', 'mandoc', 'less')}
        known |= {('man.conf', '5'), ('mandoc.db', '5'), ('makewhatis', '8'), ('mdoc', '7'), ('man', '7')}
    allow, used, bad = allowed(top), set(), []
    for p in pages:
        bad += check(p, known, allow, used)
    bad += told(top, known)
    bad += ['linux-allowed.txt: no line of %s has "%s" any more' % a[:2] for a in allow if a not in used]
    asked = os.access(opts['--mandoc'], os.X_OK) if opts['--mandoc'] else False
    if asked:
        bad += mandoc_lint(opts['--mandoc'], pages)
    for b in bad:
        print(b)
    print('MAN LINT %s (%d pages%s)' % (
        'FAIL' if bad else 'PASS', len(pages), '' if asked else '; mandoc not built, its lint not asked'))
    sys.exit(1 if bad else 0)


if __name__ == '__main__':
    main()
