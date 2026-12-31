"""redir.py - a USB device made of software (W60-S06): the device's end of the
usbredir protocol (0.7), which QEMU's usb-redir speaks over a socket. A
device is a subclass of Device with descriptors, answers to its class
requests, and what it does with isochronous, bulk and interrupt packets.
QEMU's own xHCI carries it to Burrow, so the driver sees a device as
usual. It answers what a host needs and refuses the rest with a stall.
Docs: docs/04-plan/waves/WAVE-60-chat-and-calls.md (S06, S07)."""
import os
import selectors
import socket
import struct
import time

HELLO, CONNECT, DISCONNECT, RESET, INTERFACES, ENDPOINTS, SET_CONFIG, GET_CONFIG, CONFIG_STATUS, SET_ALT, \
    GET_ALT, ALT_STATUS, START_ISO, STOP_ISO, ISO_STATUS, START_INT, STOP_INT, INT_STATUS = range(18)
CANCEL = 21
CONTROL, BULK, ISO, INTERRUPT = 100, 101, 102, 103
OK, CANCELLED, STALL = 0, 1, 4
BULK_HEAD = struct.Struct("<BBHIH")   # endpoint, status, length, stream, length above 16 bits
# device_connect with a release, ep_info with packet sizes, 64-bit ids, bulk
# lengths of 32 bits: QEMU wants the last three before it puts a device on an
# xHCI.
CAPS = 1 << 1 | 1 << 4 | 1 << 5 | 1 << 6
HELLO_HEAD, HEAD = struct.Struct("<III"), struct.Struct("<IIQ")  # hellos go before the ids are agreed
FULL, HIGH = 1, 2
INVALID = 255
TICK_S = 0.001


def parse(config):
    """A configuration's interfaces: {(number, alt): (class, sub, proto, [(address, type, bytes, interval)])}."""
    out, cur, i = {}, None, 0
    while i < len(config):
        d = config[i:i + config[i]]
        if d[1] == 4:
            cur = []
            out[d[2], d[3]] = (d[5], d[6], d[7], cur)
        elif d[1] == 5:
            cur.append((d[2], d[3] & 3, struct.unpack_from("<H", d, 4)[0] & 0x7FF, d[6]))
        i += d[0]
    return out


class Device:
    speed = FULL
    device = b""              # descriptors
    config = b""
    strings = {}

    def __init__(self):
        self.settings = parse(self.config)
        self.alt = {n: 0 for n, _ in self.settings}
        self.streams = set()  # isochronous endpoints that run
        self.configured = 0
        self.buf = b""
        self.head = HELLO_HEAD
        self.asked = []       # bulk IN transfers that wait: (ident, endpoint, bytes)

    # What a device does ------------------------------------------------
    def request(self, kind, req, value, index, data, length):
        """A class or vendor request: bytes for IN, anything for OUT, None to stall."""
        return None

    def iso_out(self, ep, data):
        pass

    def tick(self, now):
        """Called about every millisecond."""

    # What it calls -----------------------------------------------------
    def send(self, kind, body, ident=0):
        head = HELLO_HEAD if kind == HELLO else HEAD
        self.sock.sendall(head.pack(kind, len(body), ident) + body)

    def iso_in(self, ep, data, ident=0):
        self.send(ISO, struct.pack("<BBH", ep, OK, len(data)) + data, ident)

    def bulk_in(self, data):
        """Answers the oldest bulk IN transfer with up to what it asked for."""
        ident, ep, _ = self.asked.pop(0)
        self.send(BULK, BULK_HEAD.pack(ep, OK, len(data) & 0xFFFF, 0, len(data) >> 16) + data, ident)

    # The protocol ------------------------------------------------------
    def serve(self, path, say=print):
        """Waits for QEMU on a Unix socket and is its device until it hangs up."""
        if os.path.exists(path):
            os.unlink(path)
        with socket.socket(socket.AF_UNIX) as door:
            door.bind(path)
            door.listen(1)
            say("ready", flush=True)
            self.sock, _ = door.accept()
        self.send(HELLO, b"burrow test device".ljust(64, b"\0") + struct.pack("<I", CAPS))
        with selectors.DefaultSelector() as sel:
            sel.register(self.sock, selectors.EVENT_READ)
            due = time.monotonic()
            while True:
                try:
                    if sel.select(max(0, due - time.monotonic())) and not self.receive():
                        return
                    now = time.monotonic()
                    if now >= due:
                        self.tick(now)
                        due = max(due + TICK_S, now - 0.05)
                except ConnectionError:  # it hung up while this was talking
                    return

    def receive(self):
        try:
            b = self.sock.recv(1 << 18)
        except ConnectionError:
            b = b""
        self.buf += b
        at = 0
        while len(self.buf) - at >= self.head.size:
            kind, length, ident = self.head.unpack_from(self.buf, at)
            body = at + self.head.size
            if len(self.buf) < body + length:
                break
            self.head = HEAD
            self.packet(kind, ident, self.buf[body:body + length])
            at = body + length
        self.buf = self.buf[at:]
        return bool(b)

    def packet(self, kind, ident, b):
        if kind == HELLO:
            self.describe()
            d = self.device
            self.send(CONNECT, bytes([self.speed]) + d[4:7] + d[8:14])
        elif kind == RESET:
            self.streams.clear()
        elif kind == SET_CONFIG:
            self.configured = b[0]
            self.describe()
            self.send(CONFIG_STATUS, bytes([OK, b[0]]), ident)
        elif kind == GET_CONFIG:
            self.send(CONFIG_STATUS, bytes([OK, self.configured]), ident)
        elif kind == SET_ALT:
            ok = (b[0], b[1]) in self.settings
            if ok:
                self.alt[b[0]] = b[1]
                self.streams -= {e[0] for (n, _), s in self.settings.items() if n == b[0] for e in s[3]}
            self.describe()
            self.send(ALT_STATUS, bytes([OK if ok else STALL, b[0], self.alt.get(b[0], 0)]), ident)
        elif kind == GET_ALT:
            self.send(ALT_STATUS, bytes([OK, b[0], self.alt.get(b[0], 0)]), ident)
        elif kind == START_ISO:
            self.streams.add(b[0])
            self.send(ISO_STATUS, bytes([OK, b[0]]), ident)
        elif kind == STOP_ISO:
            self.streams.discard(b[0])
            self.send(ISO_STATUS, bytes([OK, b[0]]), ident)
        elif kind in (START_INT, STOP_INT):
            self.send(INT_STATUS, bytes([OK, b[0]]), ident)
        elif kind == ISO:
            self.iso_out(b[0], b[4:])
        elif kind == BULK and b[0] & 0x80:
            _, _, low, _, high = BULK_HEAD.unpack_from(b)
            self.asked.append((ident, b[0], high << 16 | low))
        elif kind == CANCEL and any(a[0] == ident for a in self.asked):
            ep = next(a[1] for a in self.asked if a[0] == ident)
            self.asked = [a for a in self.asked if a[0] != ident]
            self.send(BULK, BULK_HEAD.pack(ep, CANCELLED, 0, 0, 0), ident)
        elif kind == CONTROL:
            self.control(ident, b)

    def describe(self):
        """Tells QEMU the interfaces and endpoints of the settings chosen."""
        ifs = sorted((n, self.settings[n, a]) for n, a in self.alt.items())
        self.send(INTERFACES, struct.pack("<I", len(ifs)) + b"".join(
            bytes(row).ljust(32, b"\0") for row in ([n for n, _ in ifs], *([s[i] for _, s in ifs] for i in range(3)))))
        types, intervals, owner, sizes = [INVALID] * 32, [0] * 32, [0] * 32, [0] * 32
        types[0] = types[16] = 0
        for n, s in ifs:
            for address, typ, size, interval in s[3]:
                i = (address & 0x80) >> 3 | address & 0xF
                types[i], intervals[i], owner[i], sizes[i] = typ, interval, n, size
        self.send(ENDPOINTS, bytes(types) + bytes(intervals) + bytes(owner) + struct.pack("<32H", *sizes))

    def control(self, ident, b):
        ep, req, kind, _, value, index, length = struct.unpack_from("<BBBBHHH", b)
        data, answer = b[10:], None
        if kind == 0x80 and req == 6:
            answer = self.descriptor(value >> 8, value & 0xFF)
        elif kind & 0x60 == 0:
            answer = b"\0\0" if kind & 0x80 else b""
        else:
            answer = self.request(kind, req, value, index, data, length)
        status = STALL if answer is None else OK
        reply = answer[:length] if answer and kind & 0x80 else b""
        n = len(reply) if kind & 0x80 else len(data) if status == OK else 0
        self.send(CONTROL, struct.pack("<BBBBHHH", ep, req, kind, status, value, index, n) + reply, ident)

    def descriptor(self, typ, index):
        if typ == 1:
            return self.device
        if typ == 2 and index == 0:
            return self.config
        if typ == 3 and index == 0:
            return b"\x04\x03\x09\x04"
        if typ == 3 and index in self.strings:
            s = self.strings[index].encode("utf-16-le")
            return bytes([len(s) + 2, 3]) + s
        return None


def device_descriptor(vendor, product, usb=0x0200, packet=64, name=1):
    return struct.pack("<BBHBBBBHHHBBBB", 18, 1, usb, 0, 0, 0, packet, vendor, product, 0x0100, 0, name, 0, 1)
