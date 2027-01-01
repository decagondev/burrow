#!/usr/bin/env python3
"""real-sound.py - what a real microphone heard of a real speaker (W61-S02).

Usage: real-sound.py <low.wav> <high.wav> <mute.wav>

The recordings tests/smoke/keys/real-sound.keys makes: 1000 Hz, 1600 Hz, and
1000 Hz with the volume at 0. A room is never quiet, so each note's own
strength is measured (Goertzel, on the second half of each recording) and
compared: a note must be at least RATIO times what the microphone has at
that pitch while something else, or nothing, plays.
"""
import math
import struct
import sys

LOW_HZ, HIGH_HZ, RATIO = 1000, 1600, 8


def samples(path):
    with open(path, 'rb') as f:
        data = f.read()
    channels, hz = struct.unpack_from('<HI', data, 22)
    pcm = struct.unpack(f'<{(len(data) - 44) // 2}h', data[44:44 + (len(data) - 44) // 2 * 2])[::channels]
    return pcm[len(pcm) // 2:], hz


def strength(pcm, rate, hz):
    """The amplitude of the note hz."""
    w = 2 * math.pi * hz / rate
    re = sum(v * math.cos(w * i) for i, v in enumerate(pcm))
    im = sum(v * math.sin(w * i) for i, v in enumerate(pcm))
    return 2 * math.hypot(re, im) / max(1, len(pcm))


def main():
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
