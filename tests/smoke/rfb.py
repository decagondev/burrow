"""rfb.py - a small VNC client for make remote-smoke (W56-S06): RFB 3.8
with VNC authentication, one raw picture of the whole screen, and keys.
Only what the smoke needs, so that the host needs no VNC program; DES is
the openssl command's. Never for a real connection.
Docs: docs/04-plan/waves/WAVE-56-everyday-pieces.md (S06)."""
import socket
import struct
import subprocess

RETURN, SHIFT = 0xFF0D, 0xFFE1


class Refused(Exception):
    pass


class Rfb:
    def __init__(self, port, password):
        self.s = socket.create_connection(("127.0.0.1", port), timeout=60)
        assert self.read(12).startswith(b"RFB 003."), "no VNC server"
        self.s.sendall(b"RFB 003.008\n")
        kinds = self.read(self.read(1)[0])
        if 2 not in kinds or 1 in kinds:  # VNC authentication, and no way in without it
            raise Refused("security types %s" % list(kinds))
        self.s.sendall(b"\x02")
        self.s.sendall(answer(self.read(16), password))
        if struct.unpack(">I", self.read(4))[0] != 0:
            raise Refused("wrong password")
        self.s.sendall(b"\x01")  # share the screen
        self.width, self.height = struct.unpack(">HH", self.read(4))
        self.read(16)
        self.name = self.read(struct.unpack(">I", self.read(4))[0]).decode()
        # 32 bits a pixel, little endian, red at 16
        self.s.sendall(struct.pack(">BxxxBBBBHHHBBBxxx", 0, 32, 24, 0, 1, 255, 255, 255, 16, 8, 0))
        self.s.sendall(struct.pack(">BxHi", 2, 1, 0))  # raw only

    def read(self, n):
        b = b""
        while len(b) < n:
            part = self.s.recv(n - len(b))
            if not part:
                raise Refused("the server closed the connection")
            b += part
        return b

    def screen(self):
        """The whole screen as rows of bytes, four a pixel (b, g, r, 0)."""
        w, h = self.width, self.height
        self.s.sendall(struct.pack(">BBHHHH", 3, 0, 0, 0, w, h))
        rows, missing = [bytearray(4 * w) for _ in range(h)], w * h
        while missing > 0:
            kind = self.read(1)[0]
            if kind == 2:  # a bell
                continue
            if kind == 3:  # the clipboard
                self.read(struct.unpack(">3xI", self.read(7))[0])
                continue
            assert kind == 0, "message %d" % kind
            for _ in range(struct.unpack(">xH", self.read(3))[0]):
                x, y, rw, rh, enc = struct.unpack(">HHHHi", self.read(12))
                assert enc == 0, "encoding %d" % enc
                for r in range(rh):
                    rows[y + r][4 * x:4 * (x + rw)] = self.read(4 * rw)
                missing -= rw * rh
        return rows

    def key(self, sym):
        for down in (1, 0):
            self.s.sendall(struct.pack(">BBxxI", 4, down, sym))

    def type(self, text):
        for c in text:
            self.key(RETURN if c == "\n" else ord(c))


def answer(challenge, password):
    """The challenge under DES, the password its key with each byte's bits turned round."""
    key = bytes(int("{:08b}".format(b)[::-1], 2) for b in password.encode()[:8].ljust(8, b"\0"))
    p = subprocess.run(["openssl", "enc", "-des-ecb", "-K", key.hex(), "-nopad", "-provider", "legacy", "-provider", "default"],
                       input=challenge, capture_output=True, check=True)
    return p.stdout
