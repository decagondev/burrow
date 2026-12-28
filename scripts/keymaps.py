#!/usr/bin/env python3
"""keymaps.py - the console's keyboard layouts (W56-S02), made from X's.

xkeyboard-config's symbols, the ones Xorg uses, become the binary files that
busybox's loadkmap and the kernel read (kernel/keymap/bkeymap.go), so one
name means the same layout on the console and in X: de, fr, us-intl. Only
layouts that type every letter from a to z are made: a console has no key to
switch between two alphabets, and nobody could log in with a Greek one.

Fetches xkeyboard-config and xorgproto (pinned by sha256, the versions
scripts/xorg.sh builds) once into the X cache. Needs nothing else on the
host. Never writes outside <out>. Docs: docs/06-guides/DESKTOP.md.

Usage: scripts/keymaps.py <out-dir>
"""
import hashlib
import os
import re
import struct
import sys
import tarfile
import urllib.request

X = 'https://www.x.org/releases/individual/'
SOURCES = {
    'xkeyboard-config-2.48.tar.xz': (X + 'data/xkeyboard-config/', 'b77041324f0109f77161ee43743fe04baa485866af8460d31e476ad3f7648fd5'),
    'xorgproto-2024.1.tar.xz': (X + 'proto/', '372225fd40815b8423547f5d890c5debc72e88b91088fbfb13158c20495ccb59'),
}

# Linux's K(type, value) entries (kernel/keymap/keymap.go).
KT_LATIN, KT_FN, KT_SPEC, KT_PAD, KT_DEAD, KT_CUR, KT_SHIFT, KT_LETTER = 0, 1, 2, 3, 5, 6, 7, 11
HOLE = KT_SPEC << 8
UCS_FLIP = 0xF000
KEYS, MAX_TABLES, LEVELS = 128, 256, 4  # plain, Shift, AltGr, AltGr+Shift
SHIFT, ALTGR, CTRL, ALT = 0, 1, 2, 3
KEY_RIGHT_ALT = 100


def k(typ, val):
    return typ << 8 | val


# The keys that are the same in every layout and table (kernel/keymap/us.go,
# whose test compares them).
SAME = {1: 27, 14: 127, 15: 9, 28: k(KT_SPEC, 1), 57: 32,
        29: k(KT_SHIFT, CTRL), 97: k(KT_SHIFT, CTRL), 42: k(KT_SHIFT, SHIFT), 54: k(KT_SHIFT, SHIFT),
        56: k(KT_SHIFT, ALT), KEY_RIGHT_ALT: k(KT_SHIFT, ALTGR),
        58: k(KT_SPEC, 7), 69: k(KT_SPEC, 8), 70: k(KT_SPEC, 9), 127: k(KT_SPEC, 14),
        87: k(KT_FN, 10), 88: k(KT_FN, 11), 102: k(KT_FN, 20), 110: k(KT_FN, 21), 111: k(KT_FN, 22),
        107: k(KT_FN, 23), 104: k(KT_FN, 24), 109: k(KT_FN, 25),
        103: k(KT_CUR, 3), 105: k(KT_CUR, 1), 106: k(KT_CUR, 2), 108: k(KT_CUR, 0)}
SAME.update({59 + i: k(KT_FN, i) for i in range(10)})
SAME.update({key: k(KT_PAD, v) for key, v in {
    71: 7, 72: 8, 73: 9, 74: 11, 75: 4, 76: 5, 77: 6, 78: 10, 79: 1, 80: 2, 81: 3, 82: 0, 83: 16,
    55: 12, 98: 13, 96: 14}.items()})

# X's names of the keys that differ, by Linux key code (keycodes/evdev).
KEYCODE = {'TLDE': 41, 'BKSL': 43, 'AC12': 43, 'LSGT': 86, 'AB11': 89, 'AE13': 124}
KEYCODE.update({'AE%02d' % (i + 1): 2 + i for i in range(12)})
KEYCODE.update({'AD%02d' % (i + 1): 16 + i for i in range(12)})
KEYCODE.update({'AC%02d' % (i + 1): 30 + i for i in range(11)})
KEYCODE.update({'AB%02d' % (i + 1): 44 + i for i in range(10)})
KEYCODE.update({'Lat' + c: code for c, code in zip(
    'QWERTYUIOPASDFGHJKLZXCVBNM', [*range(16, 26), *range(30, 39), *range(44, 51)])})

DEAD = {name: i for i, name in enumerate(
    'grave acute circumflex tilde diaeresis cedilla macron breve abovedot abovering doubleacute caron ogonek'.split())}


def source(name):
    """The pinned tar's members under symbols/ or keysymdef.h: {path: text}."""
    base, want = SOURCES[name]
    cache = os.path.join(os.environ.get('X11_CACHE', os.path.expanduser('~/.cache/burrow-x11')), 'dl')
    path = os.path.join(cache, name)
    if not os.path.exists(path):
        os.makedirs(cache, exist_ok=True)
        with urllib.request.urlopen(base + name, timeout=60) as r, open(path + '.part', 'wb') as f:
            f.write(r.read())
        os.replace(path + '.part', path)
    with open(path, 'rb') as f:
        if hashlib.sha256(f.read()).hexdigest() != want:
            sys.exit('keymaps: %s does not match the pinned sha256' % path)
    out = {}
    with tarfile.open(path) as t:
        for m in t:
            inside = m.name.split('/', 1)[-1]
            if m.isfile() and (inside.startswith('symbols/') or inside.endswith('/keysymdef.h')):
                out[inside] = t.extractfile(m).read().decode('utf-8', 'replace')
    return out


def keysyms(header):
    """X's keysym names: {name: character}."""
    names = {}
    for name, value, rest in re.findall(r'^#define XK_(\w+)\s+0x([0-9a-f]+)(.*)$', header, re.M):
        ucs = re.search(r'U\+([0-9A-F]{4,6})', rest)
        if ucs:
            names[name] = int(ucs.group(1), 16)
        elif int(value, 16) < 0x100:
            names[name] = int(value, 16)
    return names


def parse_sections(text):
    """A symbols file: ({section: body}, the default section's name)."""
    text = re.sub(r'//.*', '', text)
    sections, default = {}, None
    for m in re.finditer(r'((?:\b\w+\s+)*)xkb_symbols\s+"([^"]+)"\s*\{', text):
        depth, i = 1, m.end()
        while depth:
            depth += {'{': 1, '}': -1}.get(text[i], 0)
            i += 1
        sections[m.group(2)] = text[m.end():i - 1]
        if default is None or 'default' in m.group(1).split():
            default = m.group(2)
    return sections, default


class Symbols:
    def __init__(self, files):
        self.files = {p[len('symbols/'):]: parse_sections(t) for p, t in files.items()
                      if p.startswith('symbols/') and p.count('/') == 1}

    def keys(self, name, section=None, depth=0):
        """The first group's symbols of a section, its includes read: {key: [keysym names]}."""
        sections, default = self.files.get(name, ({}, None))
        body = sections.get(section or default)
        if body is None or depth > 20:
            return {}
        out = {}
        for m in re.finditer(r'(\w+\s+)?include\s+"([^"]+)"|((?:\w+\s+)?)key\s*<(\w+)>\s*\{(.*?)\}\s*;', body, re.S):
            if m.group(2):
                for part in re.split(r'[+|]', m.group(2)):
                    inc = re.fullmatch(r'([\w./-]+)(?:\(([^)]+)\))?(?::(\d))?', part.strip())
                    if inc and inc.group(3) in (None, '1'):
                        self.merge(out, self.keys(inc.group(1), inc.group(2), depth + 1), (m.group(1) or '').strip())
                continue
            symbols = re.search(r'symbols\s*\[\s*[Gg]roup1\s*\]\s*=\s*\[([^\]]*)\]', m.group(5)) or \
                re.search(r'(?:^|,|=)\s*\[([^\]]*)\]', re.sub(r'\w+\s*\[\s*\w+\s*\]\s*=\s*"[^"]*"', '', m.group(5)))
            if symbols:
                self.merge(out, {m.group(4): [s.strip() for s in symbols.group(1).split(',')]}, m.group(3).strip())
        return out

    @staticmethod
    def merge(out, new, how):
        for key, syms in new.items():
            old = out.get(key, [])
            if how == 'augment' and old:
                continue
            if how == 'replace':
                old = []
            n = max(len(old), len(syms))
            out[key] = [syms[i] if i < len(syms) and syms[i] not in ('', 'NoSymbol', 'any') else
                        old[i] if i < len(old) else 'NoSymbol' for i in range(n)]


def char(sym, names):
    """A keysym's character, or None."""
    if re.fullmatch(r'U[0-9A-Fa-f]{4,6}', sym):
        return int(sym[1:], 16)
    if re.fullmatch(r'0x[0-9A-Fa-f]+', sym):
        v = int(sym, 16)
        return v & 0xFFFFFF if v >= 0x1000000 else v if v < 0x100 else None
    if re.fullmatch(r'\d', sym):
        return ord(sym)
    return names.get(sym)


def entry(sym, names, letter):
    if sym.startswith('dead_'):
        return k(KT_DEAD, DEAD[sym[5:]]) if sym[5:] in DEAD else HOLE
    c = char(sym, names)
    if c is None or c > 0xEFFF or c < 32:
        return HOLE
    if c < 0x100:
        return k(KT_LETTER if letter else KT_LATIN, c)
    return c ^ UCS_FLIP


def keymap(keys, names):
    """The four tables of a layout, or None when it lacks a Latin letter."""
    tables = [[HOLE] * KEYS for _ in range(LEVELS)]
    for t in tables:
        for key, v in SAME.items():
            t[key] = v
    typed = set()
    for key, syms in keys.items():
        code = KEYCODE.get(key)
        if code is None:
            continue
        chars = [char(s, names) for s in syms[:LEVELS]] + [None] * LEVELS
        for level, sym in enumerate(syms[:LEVELS]):
            low, up = chars[level & ~1], chars[level | 1]
            letter = None not in (low, up) and low != up and chr(low).upper() == chr(up)
            tables[level][code] = entry(sym, names, letter)
        typed.add(chars[0])
    return tables if typed >= set(range(ord('a'), ord('z') + 1)) else None


def main():
    if len(sys.argv) != 2:
        sys.exit(__doc__.rsplit('\n\n', 1)[1])
    out = sys.argv[1]
    symbols = Symbols(source('xkeyboard-config-2.48.tar.xz'))
    names = keysyms(next(t for p, t in source('xorgproto-2024.1.tar.xz').items() if p.endswith('X11/keysymdef.h')))
    os.makedirs(out, exist_ok=True)
    made = {}
    for layout, (sections, default) in sorted(symbols.files.items()):
        if not re.fullmatch(r'[a-z]{2}|latam', layout):
            continue  # parts of layouts and vendors' keys
        for section in sections:
            tables = keymap(symbols.keys(layout, section), names)
            if tables:
                name = layout if section == default else '%s-%s' % (layout, section)
                made[name] = b'bkeymap' + bytes(int(t < LEVELS) for t in range(MAX_TABLES)) + \
                    b''.join(struct.pack('<%dH' % KEYS, *t) for t in tables)
    made['uk'] = made['gb']  # what Linux's own console calls it
    for name, data in made.items():
        with open(os.path.join(out, name + '.bmap'), 'wb') as f:
            f.write(data)
    print('keymaps: %d layouts -> %s' % (len(made), out))


if __name__ == '__main__':
    main()
