#!/usr/bin/env python3
"""locales.py - musl's translated messages for Burrow's roots (W56-S01).

musl's locales are message files only: LANG=fr_FR.UTF-8 makes strerror,
strftime and their like read $MUSL_LOCPATH/fr_FR.UTF-8, a gettext .mo. This
fetches musl-locales 0.1.0 (pinned by sha256) once into the cache and
compiles each musl-po/<lang>.po into <out>/<lang>.UTF-8, without gettext on
the host. A language is as complete as its translators left it (German has
dates only). Never writes outside <out> and its cache.
Docs: docs/04-plan/waves/WAVE-56-everyday-pieces.md (S01).

Usage: scripts/locales.py <out>
"""
import ast
import hashlib
import os
import struct
import sys
import tarfile
import urllib.request

VERSION = '0.1.0'
URL = 'https://git.adelielinux.org/adelie/musl-locales/-/archive/%s/musl-locales-%s.tar.gz' % (VERSION, VERSION)
SHA256 = '9527cb6450a247f6db8e02d837bc169c1f4e4dba3ab8e6bd997f6ff4e530808d'
MO_MAGIC = 0x950412de
MO_HEADER_BYTES = 28


def read_po(text):
    """The translated messages of a .po file: {msgid: msgstr}, as bytes."""
    out, entry, key, fuzzy = {}, {}, None, False

    def finish():
        if entry.get('msgstr') and not (fuzzy and entry.get('msgid')):
            out[entry.get('msgid', '').encode()] = entry['msgstr'].encode()

    for line in text.splitlines() + ['']:
        line = line.strip()
        if line.startswith('#~'):
            continue
        if line.startswith('#') or not line:
            if entry:
                finish()
                entry, key, fuzzy = {}, None, False
            if line.startswith('#,') and 'fuzzy' in line:
                fuzzy = True
            continue
        if not line.startswith('"'):
            word, line = line.split(None, 1)
            if word not in ('msgid', 'msgstr'):  # plurals and contexts: musl uses neither
                sys.exit('locales: cannot read %r' % word)
            if word == 'msgid' and 'msgstr' in entry:
                finish()
                entry, fuzzy = {}, False
            key = word
            entry[key] = ''
        entry[key] += ast.literal_eval(line)
    if entry:
        finish()
    return out


def mo(messages):
    """A little-endian .mo: sorted ids, no hash table (musl searches the ids)."""
    ids = sorted(messages)
    n = len(ids)
    offset = MO_HEADER_BYTES + 16 * n
    tables, data = [b'', b''], b''
    for i, strings in enumerate([ids, [messages[k] for k in ids]]):
        for s in strings:
            tables[i] += struct.pack('<II', len(s), offset + len(data))
            data += s + b'\0'
    head = struct.pack('<7I', MO_MAGIC, 0, n, MO_HEADER_BYTES, MO_HEADER_BYTES + 8 * n, 0, offset)
    return head + tables[0] + tables[1] + data


def main():
    if len(sys.argv) != 2:
        sys.exit(__doc__.rsplit('\n\n', 1)[1])
    out = sys.argv[1]
    cache = os.environ.get('FONTS_CACHE', os.path.expanduser('~/.cache/burrow-fonts'))
    tar = os.path.join(cache, 'dl', 'musl-locales-%s.tar.gz' % VERSION)
    if not os.path.exists(tar):
        os.makedirs(os.path.dirname(tar), exist_ok=True)
        with urllib.request.urlopen(URL, timeout=60) as r, open(tar + '.part', 'wb') as f:
            f.write(r.read())
        os.replace(tar + '.part', tar)
    with open(tar, 'rb') as f:
        if hashlib.sha256(f.read()).hexdigest() != SHA256:
            sys.exit('locales: %s does not match the pinned sha256' % tar)
    os.makedirs(out, exist_ok=True)
    names = []
    with tarfile.open(tar) as t:
        for m in t.getmembers():
            folder, name = os.path.split(m.name)
            if os.path.basename(folder) != 'musl-po' or not name.endswith('.po'):
                continue
            messages = read_po(t.extractfile(m).read().decode())
            names.append(name[:-3])
            with open(os.path.join(out, name[:-3] + '.UTF-8'), 'wb') as f:
                f.write(mo(messages))
    print('locales: %s -> %s' % (' '.join(sorted(names)), out))


if __name__ == '__main__':
    main()
