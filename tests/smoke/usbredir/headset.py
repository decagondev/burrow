#!/usr/bin/env python3
"""headset.py - USB sound devices for make headset-smoke (W60-S06), on
redir.py, each with a real one's configuration descriptor:

    headset.py razer  SOCKET OUT.wav    class 1.0, full speed: speakers and a
                                        microphone that hears a steady 523 Hz
    headset.py khadas SOCKET OUT.wav    class 2.0, high speed: speakers on a
                                        clock of their own, 0.2 % fast

What is played goes into OUT.wav. At the end it says which rate it was
set to, how many frames came in a millisecond while there was sound, the
gaps in it, and which switches the driver set."""
import math
import os
import struct
import sys
import wave

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import redir

ROOT = os.path.join(os.path.dirname(os.path.abspath(__file__)), "../../..")
RATE = 48000
VOICE_HZ = 523
FAST = 1.002                  # the Khadas's clock against the bus's


def real(name):
    with open(os.path.join(ROOT, "kernel/usb/testdata", name + ".hex"), encoding="ascii") as f:
        return bytes.fromhex("".join(f.read().split()))


class Sound(redir.Device):
    play = 0                  # the endpoint
    size = 2                  # bytes in a sample

    def __init__(self, path):
        super().__init__()
        self.wav = wave.open(path, "wb")
        self.wav.setparams((2, 2, RATE, 0, "NONE", ""))
        self.rate, self.packets, self.frames, self.set = 0, 0, 0, []

    def iso_out(self, ep, data):
        if ep != self.play:
            return
        if any(data):
            self.packets += 1
            self.frames += len(data) // (2 * self.size)
        n = self.size
        self.wav.writeframesraw(b"".join(data[i + n - 2:i + n] for i in range(0, len(data) - n + 1, n)))

    def close(self):
        self.wav.close()
        ms = self.packets * self.interval_ms
        print(f"headset: {self.rate} Hz, {self.frames / ms if ms else 0:.2f} frames a ms, {ms:.0f} ms of sound, "
              f"set {' '.join(self.set)}", flush=True)


class Voice:
    """What a microphone hears, a steady hz: a packet a millisecond of 16-bit
    frames; hz 0 is silence."""

    def __init__(self, hz, rate=RATE, channels=1):
        self.hz, self.rate, self.channels = hz, rate, channels
        self.said, self.sent, self.ident, self.start = 0, 0, 0, None

    def tick(self, now, device, ep):
        if ep not in device.streams:
            self.start = None
            return
        if self.start is None:
            self.start, self.sent = now, 0
        n = self.rate // 1000
        while self.sent < (now - self.start) * 1000:
            step = 2 * math.pi * self.hz / self.rate
            device.iso_in(ep, b"".join(struct.pack("<h", int(12000 * math.sin(step * (self.said + i)))) * self.channels
                                       for i in range(n)), self.ident)
            self.said, self.sent, self.ident = self.said + n, self.sent + 1, self.ident + 1


class Razer(Sound):
    speed, play, interval_ms = redir.FULL, 0x02, 1
    device = redir.device_descriptor(0x1532, 0x0A02)
    config = real("razer-headset")
    strings = {1: "Kraken"}
    mic = 0x81

    def __init__(self, path):
        super().__init__(path)
        self.voice = Voice(VOICE_HZ)

    def request(self, kind, req, value, index, data, length):
        if kind == 0x22 and req == 1:        # an endpoint's rate
            self.rate = int.from_bytes(data, "little")
            return b""
        if kind == 0x21 and req == 1:        # SET_CUR of a feature unit
            self.set.append(f"{index >> 8}:{value >> 8}:{value & 0xFF}={data.hex()}")
            return b""
        if kind == 0xA1 and value >> 8 == 2:  # a level: -40 dB to 0, now -40
            return {0x81: b"\x00\xd8", 0x82: b"\x00\xd8", 0x83: b"\x00\x00"}.get(req)
        return b"" if kind == 0x21 else None  # HID's

    def tick(self, now):
        self.voice.tick(now, self, self.mic)


class Khadas(Sound):
    speed, play, size, interval_ms = redir.HIGH, 0x01, 4, 0.125
    device = redir.device_descriptor(0x3353, 0xA002)
    config = real("khadas-tone2")
    strings = {1: "Tone2 Pro"}
    clock = 0x81
    rates = (44100, 48000, 96000)

    def __init__(self, path):
        super().__init__(path)
        self.rate, self.ident, self.last = 44100, 0, 0.0

    def request(self, kind, req, value, index, data, length):
        unit = index >> 8
        if (unit, value) == (41, 0x0100):
            if kind == 0xA1 and req == 2:
                return struct.pack("<H", len(self.rates)) + b"".join(struct.pack("<III", r, r, 0) for r in self.rates)
            if kind == 0xA1:
                return struct.pack("<I", self.rate)
            self.rate = struct.unpack("<I", data)[0]
            return b""
        if kind == 0x21:
            self.set.append(f"{unit}:{value >> 8}={data.hex()}")
            return b""
        return b"\x01" if unit == 40 else None

    def tick(self, now):
        if self.clock in self.streams and now - self.last >= 0.001:
            self.last = now
            self.iso_in(self.clock, struct.pack("<I", int(self.rate * FAST / 8000 * 65536)), self.ident)
            self.ident += 1


def main():
    kind = {"razer": Razer, "khadas": Khadas}[sys.argv[1]]
    device = kind(sys.argv[3])
    try:
        device.serve(sys.argv[2])
    finally:
        device.close()


if __name__ == "__main__":
    main()
