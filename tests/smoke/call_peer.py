"""call_peer.py - the far end of W60's calls: a WebRTC peer (aiortc) in the
room of tests/smoke/chat-server.py (--peer), which sees it as one more
page. It answers the offer a page sends as {"t":"signal","sdp":...}, plays
a steady 700 Hz to it, and keeps what it hears in <outdir>/far.wav, 48000 Hz
mono, for tests/smoke/checkwav.py. A page that sends pictures is sent some
and told what the peer sees (tests/smoke/call_eyes.py, W60-S08).
{"t":"signal","bye":true} ends the call.

Runs aiortc's loop in a thread of its own; never listens anywhere but where
ICE asks. Docs: docs/04-plan/waves/WAVE-60-chat-and-calls.md (S05, S08).
"""
import asyncio
import fractions
import os
import threading
import time
import wave

import numpy
from aiortc import MediaStreamTrack, RTCPeerConnection, RTCSessionDescription
from aiortc.mediastreams import MediaStreamError
from av import AudioFrame

import call_eyes

RATE = 48000
FRAME = RATE // 50  # 20 ms, an Opus packet
TONE_HZ, LEVEL = 700, 9000


class Tone(MediaStreamTrack):
    kind = 'audio'

    def __init__(self):
        super().__init__()
        self.n, self.start = 0, time.monotonic()

    async def recv(self):
        await asyncio.sleep(max(0, self.start + self.n / RATE - time.monotonic()))
        t = (self.n + numpy.arange(FRAME)) / RATE
        v = (LEVEL * numpy.sin(2 * numpy.pi * TONE_HZ * t)).astype(numpy.int16)
        f = AudioFrame.from_ndarray(v.reshape(1, -1), format='s16', layout='mono')
        f.sample_rate, f.pts, f.time_base = RATE, self.n, fractions.Fraction(1, RATE)
        self.n += FRAME
        return f


class Peer:
    """A page to the room: send(m) is given every signal."""

    def __init__(self, out, say, answer):
        self.out, self.say, self.answer = out, say, answer
        self.pc = self.eyes = None
        self.tasks = set()
        self.loop = asyncio.new_event_loop()
        threading.Thread(target=self.loop.run_forever, daemon=True).start()

    def send(self, m):
        if m.get('t') == 'signal':
            asyncio.run_coroutine_threadsafe(self.guarded(m), self.loop)

    async def guarded(self, m):
        try:
            await (self.hang_up() if m.get('bye') else self.take(m['sdp']))
        except Exception as e:  # the smoke reads it
            self.say('peer failed:', repr(e))

    async def take(self, sdp):
        pc = self.pc = RTCPeerConnection()

        @pc.on('connectionstatechange')
        def state():
            self.say('peer', pc.connectionState)

        @pc.on('track')
        def track(t):
            if t.kind == 'audio':
                self.keep(self.hear(t))
            else:
                self.eyes = call_eyes.Eyes(self.out, self.say, self.answer)
                self.keep(self.eyes.watch(t))

        await pc.setRemoteDescription(RTCSessionDescription(sdp, 'offer'))
        pc.addTrack(Tone())
        if self.eyes:
            pc.addTrack(call_eyes.Moving())
        await pc.setLocalDescription(await pc.createAnswer())
        self.answer({'t': 'signal', 'sdp': pc.localDescription.sdp})

    def keep(self, coroutine):
        task = self.loop.create_task(coroutine)
        self.tasks.add(task)
        task.add_done_callback(self.tasks.discard)

    async def hear(self, track):
        with wave.open(os.path.join(self.out, 'far.wav'), 'wb') as w:
            w.setnchannels(1)
            w.setsampwidth(2)
            w.setframerate(RATE)
            try:
                while True:
                    f = await track.recv()
                    v = f.to_ndarray().reshape(-1)
                    w.writeframes(v[::len(f.layout.channels)].tobytes())
            except MediaStreamError:
                pass

    async def hang_up(self):
        if self.pc:
            await self.pc.close()
            if self.eyes:
                self.eyes.done()
            self.pc = self.eyes = None
