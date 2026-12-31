#!/usr/bin/env python3
"""lsusb2desc.py - W60-S06: turn `lsusb -v`'s text back into a device's
configuration descriptor, as hex for a host test (kernel/usb/testdata).

    lsusb2desc.py dump.txt VVVV:PPPP > kernel/usb/testdata/name.hex

People publish lsusb dumps of devices nobody here has. lsusb prints a
descriptor's fields in their order, so each is put back by its name's
prefix; bLength decides how long it is (fields lsusb left out are zero).
Strings and HID report descriptors are not kept. Only the first
configuration is taken. Docs: docs/04-plan/waves/WAVE-60-chat-and-calls.md."""
import re
import sys



def field(name, value):
    """The field's bytes."""
    hexed = re.match(r"0x([0-9a-fA-F]+)", value)
    if name.startswith("bcd"):
        hi, lo = value.split()[0].split(".")
        return int(hi + lo, 16).to_bytes(2, "little")
    if name == "MaxPower":
        return bytes([int(re.match(r"\d+", value)[0]) // 2])
    if name.startswith("guid"):  # lsusb prints the bytes in their order
        return bytes.fromhex(re.sub(r"[^0-9a-fA-F]", "", value))
    n = int(hexed[1], 16) if hexed else int(re.match(r"\d+", value)[0])
    if name.startswith("bm") and hexed:
        return n.to_bytes(len(hexed[1]) // 2, "little")
    if name in ("bmFormats", "bmChannelConfig"):  # some versions print them in decimal
        return n.to_bytes(4, "little")
    if name.startswith("tSam"):
        return n.to_bytes(3, "little")
    if name.startswith("dw"):
        return n.to_bytes(4, "little")
    if name.startswith("w"):
        return n.to_bytes(2, "little")
    return bytes([n & 0xFF])


def descriptors(lines):
    """Each descriptor's bytes, from the configuration on."""
    cur, length, size = None, 0, 4
    for line in lines:
        m = re.match(r"\s+((?:b|w|i|t|bm|ba|bcd|Ba|dw|guid)[A-Za-z0-9]*|MaxPower)\s*(?:\(\s*\d+\)|\[\s*\d+\])?\s+(\S.*)", line)
        junk = re.match(r"\s+junk at descriptor end:((?: [0-9a-f]{2})+)", line)
        if junk and cur is not None:
            cur += bytes.fromhex(junk[1])
        if not m or not re.match(r"[\d{]", m[2]):
            continue
        name, value = m[1], m[2]
        if name == "bLength":
            if cur is not None:
                yield (cur + bytes(length))[:length]
            length = int(value.split()[0])
            cur = bytes([length])
        elif cur is not None:
            b = field(name, value)
            if name == "bControlSize":
                size = b[0]
            elif name == "bmControls" and b[1:]:  # a camera's: lsusb prints 4 bytes of however many there are
                b = b[:size]
            cur += b
    if cur is not None:
        yield (cur + bytes(length))[:length]


def main():
    text = open(sys.argv[1], encoding="utf-8", errors="replace").read()
    vendor, product = sys.argv[2].lower().split(":")
    devices = re.split(r"(?m)^(?=Bus \d+ Device|Device Descriptor:)", text)
    for dev in devices:
        if f"idVendor           0x{vendor}" not in dev or f"idProduct          0x{product}" not in dev:
            continue
        config = dev.split("Configuration Descriptor:")[1]
        config = re.split(r"(?m)^(?:Device|Binary Object|Debug|can't|\S)", config)[0]
        out = b"".join(d for d in descriptors(config.splitlines()) if d[1] != 0x22)
        out = out[:2] + len(out).to_bytes(2, "little") + out[4:]
        for i in range(0, len(out), 32):
            print(out[i:i + 32].hex())
        return
    sys.exit(f"no {vendor}:{product} in {sys.argv[1]}")


if __name__ == "__main__":
    main()
