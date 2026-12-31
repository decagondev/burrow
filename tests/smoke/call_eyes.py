"""call_eyes.py - the video side of W60's far end (tests/smoke/call_peer.py,
make video-call-smoke): the moving picture it sends, and what it makes of
the pictures it is sent. Eyes names each one: "camera" (webcam.py's bars),
"window" (nearly all of it is xhello's) or "screen" (xhello's colours with
other things around), tells the page the first time it sees each, and keeps
the last of each as <outdir>/far-<name>.ppm; done() says how many came and
how many a second.

Never decides whether that is good enough: tests/smoke/alpine-video-host.sh
does. Docs: docs/04-plan/waves/WAVE-60-chat-and-calls.md (S08).
"""
import os
import time

import numpy
from aiortc import VideoStreamTrack
from aiortc.mediastreams import MediaStreamError
from av import VideoFrame

WIDTH, HEIGHT, BLOCK, STEP = 640, 480, 120, 8
# webcam.py's eight bars, red, green and blue on or off
BARS = numpy.array([[1, 1, 1], [1, 1, 0], [0, 1, 1], [0, 1, 0], [1, 0, 1], [1, 0, 0], [0, 0, 1], [0, 0, 0]], bool)
INKS = ((0xE0, 0x30, 0x30), (0x30, 0xC0, 0x50), (0x30, 0x60, 0xE0))  # user/x11/xhello.c's rectangles
PAPER = (0x20, 0x24, 0x30)
NEAR = 28          # how far a colour may be off after VP8
INK_SHARE = 0.003  # of the picture, for each of the three
WINDOW_SHARE = 0.5  # of the picture is xhello's, in a window


class Moving(VideoStreamTrack):
    """An orange block going round on blue, 30 pictures a second."""

    async def recv(self):
        pts, base = await self.next_timestamp()
        n = pts // 3000
        a = numpy.empty((HEIGHT, WIDTH, 3), numpy.uint8)
        a[:] = (20, 60, 160)
        x = n * STEP % (WIDTH - BLOCK)
        a[180:180 + BLOCK, x:x + BLOCK] = (240, 140, 20)
        f = VideoFrame.from_ndarray(a, format='rgb24')
        f.pts, f.time_base = pts, base
        return f


def share(a, colour):
    return (abs(a.astype(int) - colour).max(axis=2) < NEAR).mean()


def name(a):
    """What a picture (height, width, 3) shows, or None."""
    h, w = a.shape[:2]
    places = [int((i + 0.5) * w / 8) for i in range(8)]
    if ((a[h // 4, places] > 128) == BARS).all():
        return 'camera'
    small = a[::2, ::2]
    inks = [share(small, c) for c in INKS]
    if min(inks) < INK_SHARE:
        return None
    return 'window' if sum(inks) + share(small, PAPER) > WINDOW_SHARE else 'screen'


class Eyes:
    def __init__(self, out, say, tell):
        self.out, self.say, self.tell = out, say, tell
        self.seen = {}  # name: [count, first time, last time, size, picture]

    async def watch(self, track):
        try:
            while True:
                a = (await track.recv()).to_ndarray(format='rgb24')
                self.look(name(a), a, time.monotonic())
        except MediaStreamError:
            pass

    def look(self, what, a, now):
        if what is None:
            return
        size = f'{a.shape[1]}x{a.shape[0]}'
        if what not in self.seen:
            self.seen[what] = [0, now, now, size, a]
            self.say('peer sees', what, size)
            self.tell({'t': 'signal', 'sees': what, 'size': size})
        s = self.seen[what]
        s[0] += 1
        s[2:] = now, size, a

    def done(self):
        for what, (n, first, last, size, a) in self.seen.items():
            with open(os.path.join(self.out, f'far-{what}.ppm'), 'wb') as f:
                f.write(b'P6\n%d %d\n255\n' % (a.shape[1], a.shape[0]) + a.tobytes())
            self.say(f'peer saw {what}: {n} pictures, the last {size}, {n / max(last - first, 1):.1f} a second')
        self.seen = {}
