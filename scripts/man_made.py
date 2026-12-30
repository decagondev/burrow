"""man_made.py - manual pages that have to be made or fetched (W58-S07), for
scripts/man-brand.py: each function gets the cache folder, the build folder,
an empty folder and the names of the disk's programs, and gives the paths of
the pages it wrote there. busybox's come from each applet's own --help, one
short page an applet; ripgrep prints its page; curl's and podman's are made
from their sources with their own tools; git's are its release's.
Never changes a source tree. A tool that fails is an error; a source that is
not there gives no pages, and man-brand.py then names the program.
Docs: docs/04-plan/waves/WAVE-58-manual.md (S07).
"""
import glob
import hashlib
import os
import re
import shutil
import subprocess
import tarfile
import urllib.request

# kernel.org's sha256sums.asc on 2026-12-30
GIT_PAGES = ('2.56.1', '6ea093f15745a9ac85fe1b1d4fe488413d54e68d0fcb10bab62f047f362cf6de')
# Applets whose --help says nothing: what they take and do
SILENT = {'true': ('', 'do nothing, successfully'), 'false': ('', 'do nothing, unsuccessfully'),
          'test': (' expression', 'check files and compare values'), 'echo': (' [-neE] [argument]...', 'print arguments')}
SAME = {'[': 'test', '[[': 'test', 'sh': 'ash', 'egrep': 'grep', 'fgrep': 'grep'}  # applets whose page is another's


def one(pattern):
    found = sorted(glob.glob(pattern))
    return found[-1] if found else None


def run(args, **kw):
    done = subprocess.run(args, capture_output=True, **kw)
    if done.returncode:
        raise SystemExit('man_made: %s: %s' % (args[0], done.stderr.decode(errors='replace')[-600:]))
    return done.stdout.decode('utf-8')


def write(tmp, name, text):
    path = os.path.join(tmp, name)
    with open(path, 'w', encoding='utf-8') as f:
        f.write(text)
    return path


def plain(text):
    return text.replace('\\', '\\e').replace('-', '\\-')


def literal(text):
    """Lines as they are, for a no-fill block."""
    return '.nf\n%s\n.fi\n' % re.sub(r"^([.'])", r'\\&\1', plain(text), flags=re.M).rstrip('\n')


def applet(name, text):
    """The page of one busybox applet, from what its --help prints; None if that is nothing."""
    m = re.search(r'^Usage: (.*?)(?:\n\n(.*))?\Z', text, re.S | re.M)
    if not m and name not in SILENT:
        return None
    if m:
        usage, rest = m.group(1).strip('\n'), (m.group(2) or '').strip('\n')
        short = rest.split('\n', 1)[0].rstrip('.')
        if not short or short[0] in '\t -':
            short = 'a program of busybox'
        elif not short[1:2].isupper():
            short = short[0].lower() + short[1:]
    else:
        usage, rest, short = name + SILENT[name][0], '', SILENT[name][1]
    page = '.TH "%s" "1" "" "busybox"\n.SH NAME\n%s \\- %s\n.SH SYNOPSIS\n%s' % (name.upper(), name, plain(short), literal(usage))
    if rest:
        page += '.SH DESCRIPTION\n' + literal(rest.expandtabs(8))
    return page + '.SH SEE ALSO\n.BR busybox (1)\n'


def busybox_page(names):
    return r'''.TH "BUSYBOX" "1" "" "busybox"
.SH NAME
busybox \- many small programs in one
.SH SYNOPSIS
.B busybox
.I program
.RI [ argument ...]
.SH DESCRIPTION
Most programs in /bin are this one under another name.
Each has a page of its own, made from what it says with
.BR \-\-help .
They have fewer options than those of the GNU project, which are on the disk
/opt/dev and come first where it is there.
.PP
The programs are:
.PP
%s
.SH SEE ALSO
.BR bash (1)
''' % ',\n'.join(plain(n) for n in names)


def busybox(cache, build, tmp, programs):
    """The applets, but not those whose page another program on the root has."""
    prog = os.path.abspath(os.path.join(build, 'busybox'))
    if not os.path.isfile(prog):
        return []
    other = {os.path.basename(p).rsplit('.', 1)[0] for p in glob.glob(os.path.join(build, 'man/pages/man*/*'))} | programs
    names = run([prog, '--list']).split()
    out = [write(tmp, 'busybox.1', busybox_page(names))]
    for name in names:
        if name in other or name in SAME or name == 'busybox':
            continue
        said = subprocess.run([prog, name, '--help'], capture_output=True, stdin=subprocess.DEVNULL, timeout=20)
        page = applet(name, (said.stdout + said.stderr).decode('utf-8', 'replace'))
        if page is None:
            raise SystemExit('man_made: busybox %s --help says nothing: it needs a line in SILENT' % name)
        out.append(write(tmp, name + '.1', page))
    return out + [write(tmp, name + '.1', '.so man1/%s.1\n' % SAME[name]) for name in names if name in SAME]


def git(cache, build, tmp, programs):
    if 'git' not in programs:
        return []
    ver, sha = GIT_PAGES
    tar = os.path.join(cache, 'burrow-dev/dl/git-manpages-%s.tar.xz' % ver)
    if not one(os.path.join(cache, 'burrow-dev/src/git-' + ver)):
        raise SystemExit('man_made: git is not %s any more: GIT_PAGES' % ver)
    if not os.path.exists(tar):
        with urllib.request.urlopen('https://www.kernel.org/pub/software/scm/git/' + os.path.basename(tar)) as r:
            with open(tar + '.part', 'wb') as f:
                shutil.copyfileobj(r, f)
        os.rename(tar + '.part', tar)
    with open(tar, 'rb') as f:
        if hashlib.sha256(f.read()).hexdigest() != sha:
            raise SystemExit('man_made: %s does not match the pinned sha256' % tar)
    with tarfile.open(tar) as t:
        return [write(tmp, os.path.basename(m.name), t.extractfile(m).read().decode('utf-8')) for m in t.getmembers()
                if m.isfile() and re.fullmatch(r'(\./)?man[157]/[\w.-]+\.[157]', m.name)]


def ripgrep(cache, build, tmp, programs):
    rg = os.path.abspath(os.path.join(build, 'dev-root/bin/rg'))
    return [write(tmp, 'rg.1', run([rg, '--generate', 'man']))] if os.path.exists(rg) else []


def curl(cache, build, tmp, programs):
    src = one(os.path.join(cache, 'burrow-net/src/curl-*'))
    if not src:
        return []
    opts = os.path.join(src, 'docs/cmdline-opts')
    files = sorted(f for f in os.listdir(opts) if re.fullmatch(r'[a-z0-9][\w.-]*\.md', f))  # not _NAME.md and its like
    return [write(tmp, 'curl.1', run(['perl', '../../scripts/managen', '-d', '.', '-I', '../../include', 'mainpage'] + files, cwd=opts))]


def netsurf(cache, build, tmp, programs):
    page = one(os.path.join(cache, 'burrow-net/src/netsurf-all-*/netsurf/docs/netsurf-fb.1'))
    return [shutil.copy(page, os.path.join(tmp, 'netsurf.1'))] if page and 'netsurf' in programs else []


def python(cache, build, tmp, programs):
    page = one(os.path.join(cache, 'burrow-python/src/Python-*/Misc/python.man'))
    return [shutil.copy(page, os.path.join(tmp, 'python3.1'))] if page else []


def dunst(cache, build, tmp, programs):
    docs = one(os.path.join(cache, 'burrow-gtk/src/dunst-*/docs'))
    if not docs or 'dunst' not in programs:
        return []
    out = []
    for pod, page in (('dunst.1.pod.in', 'dunst.1'), ('dunst.5.pod', 'dunst.5'), ('dunstctl.pod', 'dunstctl.1'), ('dunstify.pod', 'dunstify.1')):
        with open(os.path.join(docs, pod), encoding='utf-8') as f:
            src = write(tmp, pod + '.txt', re.sub(r'##?SYSCONFDIR##?|@\w+@', '/opt/gtk/etc/xdg', f.read()))
        out.append(write(tmp, page, run(['pod2man', '-u', '--name', page[:-2].upper(), '--section', page[-1], src])))
    return out


def podman(cache, build, tmp, programs):
    """podman's Markdown, its include lines filled in by its own script, through its own copy of go-md2man."""
    src = one(os.path.join(cache, 'burrow-pod/src/podman-*'))
    if not src or 'podman' not in programs:
        return []
    tool, work = os.path.abspath(os.path.join(tmp, 'go-md2man')), os.path.join(tmp, 'work')
    run(['go', 'build', '-mod=vendor', '-o', tool, './vendor/github.com/cpuguy83/go-md2man/v2'], cwd=os.path.join(src, 'test/tools'))
    for part in ('docs', 'hack'):
        shutil.copytree(os.path.join(src, part), os.path.join(work, part), symlinks=True)
    run(['python3', 'hack/markdown-preprocess'], cwd=work)
    out, md = [], os.path.join(work, 'docs/source/markdown')
    for f in sorted(os.listdir(md)):
        if not re.fullmatch(r'(podman[\w-]*|quadlet)\.[1-8]\.md', f):
            continue
        with open(os.path.join(md, f), encoding='utf-8') as g:  # links to other pages: their names alone, as podman's Makefile does
            write(tmp, f, re.sub(r'\[(podman[^\]]*)\]\([^)]*\)', r'\1', g.read()).replace('\\\n', '\n'))
        out.append(os.path.join(tmp, f[:-3]))
        run([tool, '-in', os.path.join(tmp, f), '-out', out[-1]])
    links = os.path.join(md, 'links')
    return out + [os.path.join(links, f) for f in sorted(os.listdir(links)) if re.fullmatch(r'podman[\w-]*\.1', f)]
