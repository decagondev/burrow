#!/usr/bin/env python3
"""bug0259.py - BUG-0259's test: tests/smoke/alpine.sh was committed without
its executable bit (from a Windows checkout, where git's core.fileMode is
false), and the Makefile runs it by its path, so on a fresh clone
`make alpine-smoke` stopped at "Permission denied". Every command a
Makefile recipe starts by the path of a tracked file (first in the line,
or after `&&`, `||`, `;`, `|`, `(` or `then`/`do`, past variable
assignments) must be mode 100755 in git's index. A Makefile naming a
644 script in that place must fail the check. Prints BUG-0259 PASS or
FAIL. Docs: docs/living/BUGS_AND_MITIGATIONS.md.
"""
import os
import re
import subprocess
import sys

TOP = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
SPLIT = re.compile(r'&&|\|\||;|\||(?<!\$)\(|\bthen\b|\bdo\b|\belse\b')
ASSIGN = re.compile(r'^[A-Za-z_][A-Za-z0-9_]*=')
WORD = re.compile(r'''^(?:"[^"]*"|'[^']*'|\$\((?:[^()]|\$\([^()]*\))*\)|[^\s$]|\$)+''')
MAKEVAR = re.compile(r'^\$\(.*\)$')  # $(if ...) or $(VAR) alone: an assignment's place, never a script


def commands(makefile_text):
    """The first word of every command in the recipes, as written."""
    for line in re.sub(r'\\\n', ' ', makefile_text).splitlines():  # a continued line is one line
        if not line.startswith('\t') or line.strip().startswith('#'):
            continue
        for part in SPLIT.split(line.split(' #', 1)[0]):
            words = part.strip().lstrip('@-').strip()
            while words:
                m = WORD.match(words)
                if not m:
                    break
                w = m.group(0)
                words = words[m.end():].strip()
                if ASSIGN.match(w) or MAKEVAR.match(w) or w in ('exec', 'env', 'nice', 'time', 'timeout'):
                    continue
                yield w.replace('$(CURDIR)/', '')
                break


def offenders(makefile_text, modes):
    return sorted({w for w in commands(makefile_text) if modes.get(w) == '100644'})


def index_modes():
    out = subprocess.run(['git', '-C', TOP, 'ls-files', '-s'], capture_output=True, text=True)
    if out.returncode != 0:
        return None
    return {l.split('\t', 1)[1]: l.split()[0] for l in out.stdout.splitlines() if '\t' in l}


def main():
    fake = '\tMEM=4G $(if $(S),SMP=$(S)) Q="$(QEMU)" tests/smoke/x.sh a b\n\t# tests/smoke/k.keys\n\t@cd w && scripts/y.py\n\tpython3 tests/z.py\n'
    if offenders(fake, {'tests/smoke/x.sh': '100644', 'scripts/y.py': '100644', 'tests/z.py': '100644'}) \
            != ['scripts/y.py', 'tests/smoke/x.sh']:
        print('BUG-0259 FAIL: the check misses a script run by its path')
        return 1
    modes = index_modes()
    if modes is None:
        print('BUG-0259 PASS (not a git checkout: nothing to check)')
        return 0
    bad = offenders(open(os.path.join(TOP, 'Makefile'), encoding='utf-8').read(), modes)
    if bad:
        print('BUG-0259 FAIL: run by their path but not executable in git '
              '(git update-index --chmod=+x): ' + ' '.join(bad))
        return 1
    print('BUG-0259 PASS (every script the Makefile runs by its path is executable in git)')
    return 0


if __name__ == '__main__':
    sys.exit(main())
