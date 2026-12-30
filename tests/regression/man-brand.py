#!/usr/bin/env python3
"""man-brand.py - scripts/man-brand.py changes of a page what it may and no
more (W58-S07): the header and footer of a man(7) and of an mdoc(7) page,
notes and a colophon, once; a page under the GFDL and an alias stay as they
are; busybox's --help becomes a page; and a program without a page is found.
Needs no build. Docs: docs/04-plan/waves/WAVE-58-manual.md (S07)."""
import importlib.util
import os
import sys
import tempfile

SCRIPTS = os.path.join(os.path.dirname(os.path.abspath(__file__)), '../../scripts')
sys.path.insert(0, SCRIPTS)
import man_made  # noqa: E402
import manpages  # noqa: E402

spec = importlib.util.spec_from_file_location('man_brand', os.path.join(SCRIPTS, 'man-brand.py'))
brand = importlib.util.module_from_spec(spec)
spec.loader.exec_module(brand)
done = 0


def check(what, ok, got=''):
    global done
    done += 1
    if not ok:
        sys.exit('MAN BRAND CASES FAIL: %s:\n%s' % (what, got))


MAN = "'\\\" t\n.TH DIG 1 \"2029-05-01\" \"dig 1.2\" \"User's Manual\"\n.SH NAME\ndig \\- make a hole\n.SH BUGS\nNone\n"
out = brand.brand(MAN, 'dig', 'dig 1.2', 'MIT')
check('.TH says Burrow', '\n.TH "DIG" "1" "2029-05-01" "Burrow"\n.SH NAME\n' in out, out)
check("the preprocessor's line stays first", out.startswith("'\\\" t\n" + brand.MARK), out)
check('the words stay', '\n.SH NAME\ndig \\- make a hole\n.SH BUGS\nNone\n.SH COLOPHON\n' in out, out)
check('the colophon names source and licence', 'comes with dig 1.2 (licence: MIT)' in out, out)
check('no notes where there are none', 'BURROW NOTES' not in out, out)
check('twice is once', brand.brand(out, 'dig', 'dig 1.2', 'MIT') == out)
check('notes', '.SH BURROW NOTES\n' in brand.brand(MAN, 'dwm', 'dwm', 'MIT'))
check('GFDL untouched', brand.brand(MAN, 'gcc', 'gcc', brand.GFDL) == MAN)
check('an alias untouched', brand.brand('.so man1/dig.1\n', 'delve', 'dig', 'MIT') == '.so man1/dig.1\n')

MDOC = '.Dd May 1, 2029\n.Dt DIG 1\n.Os Digland 4\n.Sh NAME\n.Nm dig\n.Nd make a hole\n'
out = brand.brand(MDOC, 'dig', 'dig', 'BSD')
check('.Os without another system', '\n.Os\n.Sh NAME\n' in out and '.Sh COLOPHON\n' in out, out)
out = brand.brand(MDOC.replace('.Os Digland 4\n', ''), 'dig', 'dig', 'BSD')
check('.Os where there was none', '.Dt DIG 1\n.Os\n.Sh NAME\n' in out, out)
try:
    brand.brand('no page\n', 'dig', 'dig', 'BSD')
    check('text that is no page is refused', False)
except ValueError:
    done += 1

page = man_made.applet('dig', 'BusyBox v1\n\nUsage: dig [-d N] PLACE\n\nMake a hole.\n\n\t-d N\tN deep\n')
check("--help's words are a page", '\ndig \\- make a hole\n' in page and 'dig [\\-d N] PLACE' in page and '\\-d N    N deep' in page, page)
check('an applet that says nothing', man_made.applet('dig', '') is None)

check('another name', brand.aliases('dev', {'awk', 'gawk', 'gawk-5.3.1', 'spade'}, {'gawk': '1'}) == {'awk': 'gawk', 'gawk-5.3.1': 'gawk'})
with tempfile.TemporaryDirectory() as root:
    os.makedirs(os.path.join(root, 'usr/bin'))
    for name in ('dig', 'spade', 'pledgetest', 'gohello', 'doom'):
        open(os.path.join(root, 'usr/bin', name), 'w').close()
    got = manpages.without_page(root, {'dig'})
    check('the program without a page', got == ['spade'], got)
print('MAN BRAND CASES PASS (%d)' % done)
