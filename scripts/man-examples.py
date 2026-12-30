#!/usr/bin/env python3
"""man-examples.py - the C examples in Burrow's pages compile (W58-S05, make
man-lint): each .Bd -literal of a section 2 page that is C goes to the host's
compiler with the headers of the page's SYNOPSIS, a snippet inside a
function, and must give no warning. Only checked, never run: M58's demo
builds and runs one on Burrow. Without a C compiler it says so and passes.

Usage: scripts/man-examples.py [docs/man]
Exit 1 with the compiler's words. Docs: docs/man/README.md.
"""
import glob
import os
import re
import shutil
import subprocess
import sys

ALWAYS = ['err.h', 'signal.h', 'stdint.h', 'stdio.h', 'stdlib.h', 'unistd.h']
CC = ['-D_GNU_SOURCE', '-Iuser/include', '-fsyntax-only', '-Wall', '-Werror', '-Wno-unused', '-xc', '-']
ESCAPES = [(r'\&', ''), (r'\(aq', "'"), (r'\-', '-'), (r'\e', '\\')]


def examples(page):
    """Each example of a page as a C file."""
    headers = ''.join('#include <%s>\n' % h for h in ALWAYS + re.findall(r'^\.In (\S+)', page, re.M))
    for text in re.findall(r'^\.Bd -literal.*?\n(.*?)^\.Ed', page, re.M | re.S):
        if ';' not in text:
            continue  # a command or a file, not C
        for roff, plain in ESCAPES:
            text = text.replace(roff, plain)
        own = ''.join(re.findall(r'^#include.*\n', text, re.M))
        body = re.sub(r'^#include.*\n', '', text, flags=re.M)
        yield text if 'main(' in text else '%s%svoid example(void)\n{\n%s}\n' % (headers, own, body)


def main():
    top = sys.argv[1] if len(sys.argv) > 1 else 'docs/man'
    cc = shutil.which('gcc') or shutil.which('cc')
    if not cc:
        print('MAN EXAMPLES SKIP (no C compiler)')
        return
    count, bad = 0, 0
    for path in sorted(glob.glob(os.path.join(top, 'man2/*.2'))):
        with open(path, encoding='utf-8') as f:
            page = f.read()
        for source in examples(page):
            count += 1
            r = subprocess.run([cc] + CC, input=source, capture_output=True, text=True)
            if r.returncode:
                bad += 1
                print('%s:\n%s' % (path, r.stderr))
    print('MAN EXAMPLES %s (%d of %d compile)' % ('FAIL' if bad else 'PASS', count - bad, count))
    sys.exit(1 if bad else 0)


if __name__ == '__main__':
    main()
