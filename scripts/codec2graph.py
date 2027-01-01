#!/usr/bin/env python3
"""codec2graph.py - an HD Audio codec as Linux prints it, as Burrow does (W61-S01).

Usage: codec2graph.py <codec-dump> ["where it is from"] > testdata/<name>.txt

Reads /proc/asound/card*/codec#* (the text people publish with a report of
a silent PC) and writes the lines Burrow's hardware report has for a codec
(kernel/drivers/hda/report.go), which the driver's host tests rebuild the
codec from. Linux does not print what a socket's contact says, so no
sense= is written. Only the first codec of a file is read.
"""
import re
import sys


def amp(text):
    m = re.search(r'ofs=0x(\w+), nsteps=0x(\w+), stepsize=0x(\w+), mute=(\d)', text)
    if not m:
        return None
    ofs, steps, size = (int(x, 16) for x in m.groups()[:3])
    return ofs | steps << 8 | size << 16 | int(m.group(4)) << 31


def pcm(lines):
    r = b = 0
    for line in lines:
        m = re.match(r'\s+rates \[0x(\w+)\]', line)
        r = int(m.group(1), 16) if m else r
        m = re.match(r'\s+bits \[0x(\w+)\]', line)
        b = int(m.group(1), 16) if m else b
    return b << 16 | r


def field(lines, name):
    return next((l.split(':', 1)[1].strip() for l in lines if l.strip().startswith(name + ':')), '')


def node(lines):
    nid, caps = re.match(r'Node 0x(\w+) \[.*?\] wcaps 0x(\w+)', lines[0]).groups()
    out = f'{nid} caps={int(caps, 16):x}'
    kind = int(caps, 16) >> 20 & 0xF
    if kind in (0, 1):
        out += f' pcm={pcm(lines):x}'
    if int(caps, 16) & 8:
        for bit, name, key in ((2, 'Amp-In caps', 'ampin'), (4, 'Amp-Out caps', 'ampout')):
            if int(caps, 16) & bit:
                out += f' {key}={amp(field(lines, name)) or 0:x}'
    if kind == 4:
        text = '\n'.join(lines)
        pin = re.search(r'^\s+Pincap (?:0x)?(\w+)', text, re.M)
        config = re.search(r'^\s+Pin Default 0x(\w+)', text, re.M)
        out += f' pin={int(pin.group(1), 16) if pin else 0:x} config={config.group(1) if config else "40000000"}'
    for i, line in enumerate(lines):
        m = re.match(r'\s+Connection: (\d+)', line)
        if m and int(m.group(1)) and i + 1 < len(lines):
            out += ' from=' + ','.join(re.findall(r'0x(\w+)', lines[i + 1]))
            break
    return out


def main():
    if len(sys.argv) not in (2, 3):
        sys.exit(__doc__.strip().splitlines()[2])
    with open(sys.argv[1], encoding='utf-8', errors='replace') as f:
        lines = f.read().splitlines()
    start = next(i for i, l in enumerate(lines) if l.startswith('Codec:'))
    end = next((i for i, l in enumerate(lines) if i > start and l.startswith('Codec:')), len(lines))
    lines = lines[start:end]
    at = [i for i, l in enumerate(lines) if l.startswith('Node ')] + [len(lines)]
    head = lines[:at[0]]
    afg = re.search(r'0x(\w+)', field(head, 'AFG Function Id') or field(head, 'Function Id') or '0x1').group(1)
    print(f'# {field(head, "Codec")}: {sys.argv[2] if len(sys.argv) == 3 else sys.argv[1]}')
    print(f'codec {int(field(head, "Address") or "0", 0)} id={int(field(head, "Vendor Id"), 16):08x} '
          f'subsystem={int(field(head, "Subsystem Id"), 16):08x} afg={int(afg, 16)} pcm={pcm(head):x} '
          f'ampin={amp(field(head, "Default Amp-In caps")) or 0:x} ampout={amp(field(head, "Default Amp-Out caps")) or 0:x}')
    for a, b in zip(at, at[1:]):
        print(node(lines[a:b]))


if __name__ == '__main__':
    main()
