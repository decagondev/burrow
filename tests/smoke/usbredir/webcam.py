#!/usr/bin/env python3
"""webcam.py - webcams for make webcam-smoke (W60-S07), on redir.py:

    webcam.py c920 SOCKET [HZ]  a Logitech C920 by its own descriptors: USB
                             video 1.0 at high speed over an isochronous
                             endpoint, MJPEG and YUYV in many sizes, and a
                             microphone that hears a steady HZ, or nothing
    webcam.py bulk SOCKET    a camera of version 1.1 over a bulk endpoint

They send two pictures in turn, eight coloured bars with a grey block on
the left or the right: MJPEG from bars0.jpg and bars1.jpg (640x480 only),
YUYV drawn here. Each time the host starts one it says what it sends and
both pictures' CRC-32, as /bin/cam prints them."""
import os
import struct
import sys
import time
import zlib

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import redir
from headset import Voice, real

HERE = os.path.dirname(os.path.abspath(__file__))
#        Y, Cb, Cr of white, yellow, cyan, green, magenta, red, blue, black
BARS = [(218, 128, 128), (204, 24, 140), (171, 154, 24), (157, 50, 36), (97, 206, 220), (83, 102, 232), (50, 232, 116), (30, 128, 128)]
GREY = (126, 128, 128)
SET_CUR, GET_CUR, GET_MIN, GET_MAX, GET_RES, GET_DEF = 0x01, 0x81, 0x82, 0x83, 0x84, 0x87


def yuyv(width, height, n):
    """The bars with the block at place n, as YUYV."""
    def row(block):
        out = bytearray()
        for x in range(0, width, 2):
            y, u, v = GREY if block and width // 8 + n * width // 2 <= x < 3 * width // 8 + n * width // 2 else BARS[x * 8 // width]
            out += bytes((y, u, y, v))
        return bytes(out)
    plain, block = row(False), row(True)
    top, end = height * 3 // 4, height * 11 // 12
    return plain * top + block * (end - top) + plain * (height - end)


def jpeg(n):
    with open(os.path.join(HERE, f"bars{n}.jpg"), "rb") as f:
        return f.read()


def sizes(config):
    """{(format, frame): (kind, width, height)} of a configuration."""
    out, i, fmt, kind = {}, 0, 0, ""
    while i < len(config):
        d = config[i:i + config[i]]
        if d[1] == 0x24 and d[2] in (4, 6) and len(d) > 4:
            fmt, kind = d[3], "YUYV" if d[2] == 4 else "MJPG"
        elif d[1] == 0x24 and d[2] in (5, 7) and len(d) >= 26:
            out[fmt, d[3]] = (kind, *struct.unpack_from("<HH", d, 5))
        i += d[0]
    return out


class Webcam(redir.Device):
    speed = redir.HIGH
    probe_bytes = 26
    streaming = 1             # the interface
    front = 12                # bytes in a payload's header

    def __init__(self):
        super().__init__()
        self.sizes = sizes(self.config)
        self.probe = bytearray(self.probe_bytes)
        self.level = {}
        self.pictures, self.every, self.payload = None, 0.0, 0
        self.number, self.due, self.sent = 0, 0.0, 0

    def request(self, kind, req, value, index, data, length):
        unit, ifc, selector = index >> 8, index & 0xFF, value >> 8
        if ifc == self.streaming and unit == 0 and selector in (1, 2):
            if kind == 0xA1:
                return bytes(self.probe)
            self.probe[:len(data)] = data
            self.settle()
            if selector == 2:
                self.begin()
            return b""
        if unit == self.unit and selector == 2:       # brightness
            if kind == 0x21:
                self.level[selector] = data
                print(f"webcam: brightness {struct.unpack('<h', data)[0]}", flush=True)
                return b""
            return {GET_MIN: struct.pack("<h", -64), GET_MAX: struct.pack("<h", 64), GET_RES: b"\x01\0",
                    GET_DEF: b"\0\0", GET_CUR: self.level.get(selector, b"\0\0")}.get(req)
        return None

    def settle(self):
        """Fills in what the camera decides of the probe."""
        kind, w, h = self.sizes[self.probe[2], self.probe[3]]
        size = w * h * 2
        every = struct.unpack_from("<I", self.probe, 4)[0] or 333333
        struct.pack_into("<II", self.probe, 18, size, self.need(kind, size, every))

    def begin(self):
        kind, w, h = self.sizes[self.probe[2], self.probe[3]]
        self.pictures = [jpeg(n) if kind == "MJPG" else yuyv(w, h, n) for n in (0, 1)]
        every, _, _, _, _, _, _, self.payload = struct.unpack_from("<IHHHHHII", self.probe, 4)
        self.every, self.due = every / 1e7, time.monotonic()
        self.queue = []
        print(f"webcam: sends {w}x{h} {kind}, {1 / self.every:.4g} a second, payload {self.payload}, sums "
              + " ".join(f"{zlib.crc32(p):08x}" for p in self.pictures), flush=True)

    def payloads(self):
        """The next picture, cut up."""
        p, room = self.pictures[self.number % 2], self.payload - self.front
        toggle = self.number & 1
        self.number += 1
        out = []
        for i in range(0, len(p), room):
            end = 2 if i + room >= len(p) else 0
            out.append(bytes([self.front, 0x80 | end | toggle]) + bytes(self.front - 2) + p[i:i + room])
        return out


class C920(Webcam):
    device = redir.device_descriptor(0x046D, 0x082D, name=2)
    config = real("logitech-c920")
    strings = {2: "HD Pro Webcam C920"}
    unit, eye = 3, 0x81
    queue, ident, last = [], 0, 0.0
    sound, mic = 2, 0x82      # the microphone's interface and endpoint
    voice = Voice(0, 16000, 2)

    def request(self, kind, req, value, index, data, length):
        if index & 0xFF == self.sound and index >> 8:   # the microphone's feature unit
            if kind == 0xA1 and value >> 8 == 2:
                return {0x81: b"\x00\xd8", 0x82: b"\x00\xd8", 0x83: b"\x00\x00"}.get(req)
            return b"" if kind == 0x21 else None
        return super().request(kind, req, value, index, data, length)

    def need(self, kind, size, every):
        return 3060 if kind == "MJPG" else min(3060, size * 10_000_000 // every // 8000 + self.front + 8)

    def tick(self, now):
        self.voice.tick(now, self, self.mic)
        if self.eye not in self.streams or not self.pictures:
            self.last = now
            return
        if now >= self.due and not self.queue:
            self.queue, self.due = self.payloads(), max(self.due + self.every, now - self.every)
        n = min(int((now - self.last) * 8000), 64)    # one packet a microframe
        self.last += n / 8000 if n < 64 else now - self.last
        # between pictures a header alone, as a real one does; without them
        # QEMU, which holds packets back until it has some, sends them on in a rush
        idle = bytes([self.front, 0x80 | self.number & 1]) + bytes(self.front - 2)
        for p in self.queue[:n] + [idle] * (n - len(self.queue)):
            self.iso_in(self.eye, p, self.ident)
            self.ident += 1
        del self.queue[:n]


def frame(subtype, n, w, h, *rates):
    size = w * h * 2
    return struct.pack("<BBBBBHHIIIIB", 26 + 4 * len(rates), 0x24, subtype, n, 0, w, h, size * 80, size * 240, size, rates[0],
                       len(rates)) + b"".join(struct.pack("<I", r) for r in rates)


def bulk_config():
    control = bytes([13, 0x24, 1, 0x10, 0x01, 40, 0, 0, 0x6C, 0xDC, 2, 1, 1]) \
        + bytes([18, 0x24, 2, 1, 1, 2, 0, 0, 0, 0, 0, 0, 0, 0, 3, 0, 0, 0]) + bytes([9, 0x24, 3, 2, 1, 1, 0, 1, 0])
    yuy2 = b"YUY2" + bytes.fromhex("0000100080000 0aa00389b71".replace(" ", ""))
    formats = bytes([27, 0x24, 4, 1, 1]) + yuy2 + bytes([16, 1, 0, 0, 0, 0]) + frame(5, 1, 320, 240, 333333, 666666) \
        + bytes([11, 0x24, 6, 2, 1, 1, 1, 0, 0, 0, 0]) + frame(7, 1, 640, 480, 333333)
    head = struct.pack("<BBBBHBBBBBBBBB", 15, 0x24, 1, 2, 15 + len(formats), 0x82, 0, 2, 0, 0, 0, 1, 0, 0)
    body = bytes([8, 11, 0, 2, 14, 3, 0, 0, 9, 4, 0, 0, 0, 14, 1, 0, 0]) + control \
        + bytes([9, 4, 1, 0, 1, 14, 2, 0, 0]) + head + formats + struct.pack("<BBBBHB", 7, 5, 0x82, 2, 512, 0)
    return struct.pack("<BBHBBBBB", 9, 2, 9 + len(body), 2, 1, 0, 0x80, 250) + body


class Bulk(Webcam):
    device = redir.device_descriptor(0x1D6B, 0x0102)
    config = bulk_config()
    strings = {1: "Burrow bulk camera"}
    unit, probe_bytes, front = 0xFF, 34, 2
    queue = []

    def need(self, kind, size, every):
        return 16384

    def tick(self, now):
        if not self.pictures:
            return
        while self.asked:
            if not self.queue:
                if now < self.due:
                    return
                self.queue, self.due = self.payloads(), max(self.due + self.every, now - self.every)
            room = self.asked[0][2]
            part, rest = self.queue[0][:room], self.queue[0][room:]
            self.bulk_in(part)
            if rest:
                self.queue[0] = rest
            else:
                self.queue.pop(0)   # shorter than was asked for, or a payload as long as was agreed


if __name__ == "__main__":
    if len(sys.argv) > 3:
        C920.voice.hz = int(sys.argv[3])
    {"c920": C920, "bulk": Bulk}[sys.argv[1]]().serve(sys.argv[2])
