#!/usr/bin/env python3
"""real-sound.py - what a real microphone heard of a real speaker (W61-S02).

Usage: real-sound.py <low.wav> <high.wav> <mute.wav>
       real-sound.py on <quiet.wav> <hz> <heard.wav>...

The recordings tests/smoke/keys/real-sound.keys makes: 1000 Hz, 1600 Hz, and
1000 Hz with the volume at 0. A room is never quiet, so each note's own
strength is measured (Goertzel, on the second half of each recording) and
compared: a note must be at least RATIO times what the microphone has at
that pitch while something else, or nothing, plays.
on (W61-S11): the note hz is in every half second of each file but its
first, RATIO times as strong as in the quiet one (make real-demo-smoke).
"""
import math
import struct
import sys

LOW_HZ, HIGH_HZ, RATIO = 1000, 1600, 8
PART_S = 0.5


def samples(path, part=2):
    """The left channel without its first 1/part, and the rate."""
    with open(path, 'rb') as f:
        data = f.read()
    channels, hz = struct.unpack_from('<HI', data, 22)
    pcm = struct.unpack(f'<{(len(data) - 44) // 2}h', data[44:44 + (len(data) - 44) // 2 * 2])[::channels]
    return pcm[len(pcm) // part:], hz


def strength(pcm, rate, hz):
    """The amplitude of the note hz."""
    w = 2 * math.pi * hz / rate
    re = sum(v * math.cos(w * i) for i, v in enumerate(pcm))
    im = sum(v * math.sin(w * i) for i, v in enumerate(pcm))
    return 2 * math.hypot(re, im) / max(1, len(pcm))


def on(quiet, hz, files):
    pcm, rate = samples(quiet)
    least = RATIO * max(1.0, strength(pcm, rate, hz))
    print(f'real-sound: {hz} Hz in the quiet room at {least / RATIO:.1f}')
    bad = []
    for path in files:
        pcm, rate = samples(path, 10)
        n = int(rate * PART_S)
        parts = [strength(pcm[i:i + n], rate, hz) for i in range(0, len(pcm) - n + 1, n)]
        print(f'real-sound: {path}: ' + ' '.join(f'{p:.0f}' for p in parts))
        if not parts or min(parts) < least:
            bad.append(path)
    if bad:
        sys.exit(f'REAL SOUND FAIL: {hz} Hz is not in all of ' + ', '.join(bad))
    print(f'REAL SOUND PASS ({hz} Hz heard all through)')


def main():
    if len(sys.argv) > 4 and sys.argv[1] == 'on':
        return on(sys.argv[2], int(sys.argv[3]), sys.argv[4:])
    if len(sys.argv) != 4:
        sys.exit(__doc__.strip().splitlines()[2])
    heard = {}
    for name, path in zip(('low', 'high', 'mute'), sys.argv[1:]):
        pcm, rate = samples(path)
        heard[name] = {hz: strength(pcm, rate, hz) for hz in (LOW_HZ, HIGH_HZ)}
        print(f'real-sound: {name}: {LOW_HZ} Hz at {heard[name][LOW_HZ]:.1f}, {HIGH_HZ} Hz at '
              f'{heard[name][HIGH_HZ]:.1f}, peak {max(map(abs, pcm), default=0)}')
    bad = []
    for name, hz, others in (('low', LOW_HZ, ('high', 'mute')), ('high', HIGH_HZ, ('low', 'mute'))):
        for other in others:
            if heard[name][hz] < RATIO * max(1.0, heard[other][hz]):
                bad.append(f'{hz} Hz is no louder while it plays than in {other}.wav')
    if bad:
        sys.exit('REAL SOUND SMOKE FAIL: ' + '; '.join(bad))
    print('REAL SOUND SMOKE PASS (the speaker was heard, and not when muted)')


if __name__ == '__main__':
    main()
