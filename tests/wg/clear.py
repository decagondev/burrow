#!/usr/bin/env python3
"""clear.py - nothing beside the tunnel (W56-S05): reads the pcap QEMU's
filter-dump made of Burrow's card in make wireguard-smoke and fails if a
packet carries an address, a page or a name that belongs inside the tunnel,
or if there was no WireGuard traffic to judge. Reads only.

Usage: tests/wg/clear.py <pcap> <udp-port>
"""
import ipaddress
import struct
import sys

INSIDE = [ipaddress.ip_network(n) for n in ("10.77.0.0/24", "198.51.100.0/24", "fd77::/64", "2001:db8::/32")]
WORDS = [b"through-the-tunnel", b"\x06secret\x04test"]
MIN_DATA = 100  # packets of WireGuard's type 4: the smoke moves megabytes


def packets(path):
    with open(path, "rb") as f:
        magic = struct.unpack("<I", f.read(24)[:4])[0]
        assert magic == 0xA1B2C3D4, "not a pcap"
        while len(h := f.read(16)) == 16:
            yield f.read(struct.unpack("<IIII", h)[2])


def main():
    port, data, bad = int(sys.argv[2]), 0, []
    for p in packets(sys.argv[1]):
        kind, ip = struct.unpack(">H", p[12:14])[0], p[14:]
        if kind == 0x0800:
            ends, proto, body = (ip[12:16], ip[16:20]), ip[9], ip[(ip[0] & 15) * 4:]
        elif kind == 0x86DD:
            ends, proto, body = (ip[8:24], ip[24:40]), ip[6], ip[40:]
        else:
            continue
        ends = [ipaddress.ip_address(e) for e in ends]
        if proto == 17 and port in struct.unpack(">HH", body[:4]) and body[8:12] == b"\x04\0\0\0":
            data += 1
        if any(e.version == n.version and e in n for e in ends for n in INSIDE) or any(w in p for w in WORDS):
            bad.append(f"{ends[0]} > {ends[1]} protocol {proto}")
    for b in bad[:10]:
        print("clear: beside the tunnel:", b)
    if bad or data < MIN_DATA:
        sys.exit(f"WIREGUARD FAIL: {len(bad)} packets in the clear, {data} in the tunnel")
    print(f"clear: nothing beside the tunnel ({data} packets in it)")


main()
