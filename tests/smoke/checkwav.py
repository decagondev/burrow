#!/usr/bin/env python3
"""checkwav.py - what a QEMU -audiodev wav file heard (W22-S02).

Usage: checkwav.py <file.wav> tone
       checkwav.py <file.wav> tone-among
       checkwav.py <file.wav> tones <at-least>
       checkwav.py <file.wav> sounds <at-least>
       checkwav.py <file.wav> chord <seconds> <hz> <hz> ...
       checkwav.py <file.wav> story <hz>[+<hz>...]:<seconds> ...
       checkwav.py <file.wav> steady <hz> <seconds>

tone: the file must begin with user/tone.c's two tones, in order: 440 Hz for at
least 0.9 s, then 880 Hz for at least 0.4 s, each within 2 %, told apart
by the pitch of each 100 ms (they may follow each other with no silence).
tone-among (W40-S10): the same two tones, one right after the other, among
other programs' sounds (make emu-demo-smoke records five programs in one
file, and their music has notes at 440 or 880 Hz too).
tones (W52-S05): at least that many separate pairs of those tones, each
440 Hz then at once 880 Hz (make alpine-smoke plays the pair through
mpg123, aplay and sox's play in turn; other sounds may come between).
sounds: at least that many separate sounds (a game's effects: Doom's menu
and a pistol shot in make doom-smoke).

chord (W60-S02): all these tones at the same time for at least that long
(several programs through one card), and no other note as strong as a
twentieth of them in it (what a bad mix adds).
story (W60-S10): these in turn, each for at least that long in all: of the
notes named anywhere, just those, whatever else comes between (music, then
music and a voice, then the music alone).
steady (W61-S11): this note, and from its first to its last moment, at
least that long, nowhere a gap (a program too busy to play shows here).

Sounds are found as runs of 10 ms windows whose level is above a threshold;
a run's pitch is its zero crossings per second over two. QEMU may leave the
RIFF sizes at 0 if it was stopped hard, so the data is read to the end of
the file. Exit 1 with the reason on any failure.
Docs: docs/04-plan/waves/WAVE-22-sound-tablet.md.
"""
import math
import struct
import sys

LEVEL = 1500          # 16-bit amplitude that counts as sound
WINDOW_S = 0.010
MIN_GAP_S = 0.030     # a shorter quiet stretch does not split a sound
TOLERANCE = 0.02
CHORD_WINDOW_S = 0.200
PITCH_WINDOW_S = 0.100 # 44 periods of 440 Hz: one crossing more or less is 1 %


def read_wav(path):
    b = open(path, 'rb').read()
    if b[:4] != b'RIFF' or b[8:12] != b'WAVE':
        sys.exit(f'checkwav: {path} is not a WAV file')
    pos, fmt, data = 12, None, None
    while pos + 8 <= len(b):
        cid, size = b[pos:pos + 4], struct.unpack_from('<I', b, pos + 4)[0]
        body = b[pos + 8:]
        if cid == b'fmt ':
            fmt = struct.unpack_from('<HHIIHH', body)
        if cid == b'data':
            data = body if size == 0 or size > len(body) else body[:size]
            break
        pos += 8 + size + (size & 1)
    if not fmt or data is None:
        sys.exit('checkwav: no fmt or data chunk')
    tag, channels, rate, _, _, bits = fmt
    if tag != 1 or bits != 16:
        sys.exit(f'checkwav: format {tag}, {bits} bits: want 16-bit PCM')
    n = len(data) // (2 * channels)
    left = struct.unpack_from(f'<{n * channels}h', data)[::channels]
    return rate, left


def sounds(rate, s):
    """Runs of loud windows: [(start_s, end_s, samples)]."""
    w = max(1, int(rate * WINDOW_S))
    loud = [max(abs(v) for v in s[i:i + w]) > LEVEL for i in range(0, len(s) - w + 1, w)]
    runs, start, quiet = [], None, 0
    for i, on in enumerate(loud + [False] * (int(MIN_GAP_S / WINDOW_S) + 1)):
        if on:
            start = i if start is None else start
            quiet = 0
        elif start is not None:
            quiet += 1
            if quiet * WINDOW_S >= MIN_GAP_S:
                end = i - quiet + 1
                runs.append((start * WINDOW_S, end * WINDOW_S, s[start * w:end * w]))
                start, quiet = None, 0
    return runs


def pitch(rate, s):
    crossings = sum(1 for a, b in zip(s, s[1:]) if (a < 0) != (b < 0))
    return crossings / 2 / (len(s) / rate)


def strength(rate, s, hz):
    """The amplitude of hz in s (one bin of a Hann-windowed DFT)."""
    n, re, im = len(s), 0.0, 0.0
    for i, v in enumerate(s):
        w = v * (0.5 - 0.5 * math.cos(2 * math.pi * i / n))
        re += w * math.cos(2 * math.pi * hz * i / rate)
        im += w * math.sin(2 * math.pi * hz * i / rate)
    return 4 * math.hypot(re, im) / n


def chord(rate, left, seconds, notes):
    """Fails unless the notes sound together for that long, by themselves."""
    w = int(rate * CHORD_WINDOW_S)
    together = 0.0
    for i in range(0, len(left) - w + 1, w):
        s = left[i:i + w]
        if max(map(abs, s)) <= LEVEL:
            continue
        got = [strength(rate, s, hz) for hz in notes]
        if min(got) < LEVEL:
            continue
        others = [hz for hz in range(100, 12000, 45) if all(abs(hz - n) > 25 for n in notes)]
        worst = max(others, key=lambda hz: strength(rate, s, hz))
        noise = strength(rate, s, worst)
        print(f'checkwav: {i / rate:.1f} s: ' + ', '.join(f'{hz} Hz at {g:.0f}' for hz, g in zip(notes, got)) +
              f'; else {worst} Hz at {noise:.0f}')
        if noise * 20 < min(got):
            together += CHORD_WINDOW_S
    if together < seconds:
        sys.exit(f'checkwav: FAIL {notes} Hz together for {together:.1f} s, want {seconds}')
    print(f'checkwav: PASS ({" and ".join(map(str, notes))} Hz together for {together:.1f} s)')


def story(rate, left, chapters):
    """Fails unless the chapters, (notes, seconds), come in that order."""
    w = int(rate * CHORD_WINDOW_S)
    every = sorted({hz for notes, _ in chapters for hz in notes})
    said, at, together = [], 0, 0.0
    for i in range(0, len(left) - w + 1, w):
        if at == len(chapters):
            break
        s = left[i:i + w]
        heard = {hz for hz in every if max(map(abs, s)) > LEVEL and strength(rate, s, hz) >= LEVEL}
        if not said or said[-1][1] != heard:
            said.append((i / rate, heard))
        if heard == set(chapters[at][0]):
            together += CHORD_WINDOW_S
            if together >= chapters[at][1]:
                at, together = at + 1, 0.0
    print('checkwav: ' + ', '.join(f'{t:.1f} s: {"+".join(map(str, sorted(h))) or "none"}' for t, h in said))
    if at < len(chapters):
        sys.exit(f'checkwav: FAIL chapter {at + 1}, {chapters[at][0]} Hz, only for {together:.1f} s of {chapters[at][1]}')
    print(f'checkwav: PASS (all {len(chapters)} chapters)')


def steady(rate, left, hz, seconds):
    """Fails if the note stops for a window between its first and its last."""
    w = int(rate * PITCH_WINDOW_S)
    on = [strength(rate, left[i:i + w], hz) >= LEVEL for i in range(0, len(left) - w + 1, w)]
    if True not in on:
        sys.exit(f'checkwav: FAIL no {hz} Hz at all')
    first, last = on.index(True), len(on) - on[::-1].index(True)
    gaps = [f'{i * PITCH_WINDOW_S:.1f} s' for i in range(first, last) if not on[i]]
    length = (last - first) * PITCH_WINDOW_S
    print(f'checkwav: {hz} Hz from {first * PITCH_WINDOW_S:.1f} s for {length:.1f} s, {len(gaps)} gaps')
    if gaps or length < seconds:
        sys.exit(f'checkwav: FAIL want {seconds} s without a gap; quiet at {", ".join(gaps[:20]) or "no time"}')
    print('checkwav: PASS (one note, no gap)')


def main():
    path, mode = sys.argv[1], sys.argv[2]
    rate, left = read_wav(path)
    if mode == 'story':
        spec = [a.split(':') for a in sys.argv[3:]]
        return story(rate, left, [([int(hz) for hz in notes.split('+')], float(s)) for notes, s in spec])
    if mode == 'steady':
        return steady(rate, left, int(sys.argv[3]), float(sys.argv[4]))
    found = sounds(rate, left)
    desc = ', '.join(f'{a:.2f}-{b:.2f} s at {pitch(rate, x):.0f} Hz' for a, b, x in found)
    print(f'checkwav: {path}: {rate} Hz, {len(left) / rate:.2f} s, sounds: {desc or "none"}')
    if mode in ('tone', 'tone-among', 'tones'):
        # The two tones may meet with no silence between them (SYNC, then a
        # new rate at once), so label 100 ms windows by their own pitch and
        # look for a run of 440 Hz, then a run of 880 Hz.
        w = int(rate * PITCH_WINDOW_S)
        labels = []
        for _, _, x in found:
            for i in range(0, len(x) - w + 1, w):
                got = pitch(rate, x[i:i + w])
                labels.append(next((hz for hz in (440, 880) if abs(got - hz) <= hz * TOLERANCE), 0))
        runs = []
        for hz in labels:
            if runs and runs[-1][0] == hz:
                runs[-1][1] += PITCH_WINDOW_S
            else:
                runs.append([hz, PITCH_WINDOW_S])
        tones = [(hz, d) for hz, d in runs if hz and d >= 0.2]
        print('checkwav: tones ' + ', '.join(f'{hz} Hz for {d:.1f} s' for hz, d in tones))
        pairs = sum(1 for a, b in zip(tones, tones[1:])
                    if a[0] == 440 and b[0] == 880 and a[1] >= 0.9 - PITCH_WINDOW_S and b[1] >= 0.4 - PITCH_WINDOW_S)
        if mode == 'tones':
            least = int(sys.argv[3])
            if pairs < least:
                sys.exit(f'checkwav: FAIL {pairs} pairs of 440 Hz then 880 Hz, want at least {least}')
            print(f'checkwav: PASS ({pairs} pairs of 440 Hz then 880 Hz)')
            return
        if mode == 'tone-among':
            if not pairs:
                sys.exit('checkwav: FAIL want 440 Hz for 0.9 s, then at once 880 Hz for 0.4 s, among the sounds')
        elif [hz for hz, _ in tones][:2] != [440, 880] or tones[0][1] < 0.9 - PITCH_WINDOW_S or tones[1][1] < 0.4 - PITCH_WINDOW_S:
            sys.exit('checkwav: FAIL want 440 Hz for 0.9 s, then 880 Hz for 0.4 s')
        print('checkwav: PASS (440 Hz, then 880 Hz)')
    elif mode == 'sounds':
        least = int(sys.argv[3])
        if len(found) < least:
            sys.exit(f'checkwav: FAIL {len(found)} separate sounds, want at least {least}')
        print(f'checkwav: PASS ({len(found)} separate sounds)')
    elif mode == 'chord':
        chord(rate, left, float(sys.argv[3]), [int(a) for a in sys.argv[4:]])
    else:
        sys.exit(f'checkwav: unknown mode {mode}')


if __name__ == '__main__':
    main()
