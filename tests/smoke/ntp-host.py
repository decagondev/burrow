#!/usr/bin/env python3
"""ntp-host.py - an NTP server on the host's loopback for make time-smoke
(W50-S01): every client request gets a server's answer (mode 4, stratum 2)
with the host's clock, as audit-collector.py's does for audit-ship-smoke.
Counts the requests it answers in <log>. Never listens beyond 127.0.0.1;
stops after <seconds>.

Usage: ntp-host.py <port> <log> <seconds>
Docs: docs/04-plan/waves/WAVE-50-everyday-basics.md (S01)."""
import socket
import struct
import sys
import time

NTP_DELTA = 2208988800  # 1900 to 1970

port, log, seconds = int(sys.argv[1]), sys.argv[2], float(sys.argv[3])
sock = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
sock.bind(('127.0.0.1', port))
sock.settimeout(1)
end, answered = time.time() + seconds, 0
with open(log, 'w') as f:
    f.write('listening on %d\n' % port)
    f.flush()
    while time.time() < end:
        try:
            req, addr = sock.recvfrom(512)
        except socket.timeout:
            continue
        if len(req) < 48:
            continue
        now = time.time() + NTP_DELTA
        ts = struct.pack('!II', int(now), int((now % 1) * 2**32))
        vn = (req[0] >> 3) & 7
        head = struct.pack('!BBbb', (vn << 3) | 4, 2, 6, -20) + struct.pack('!II', 0, 0x100) + b'LOCL'
        sock.sendto(head + ts + req[40:48] + ts + ts, addr)
        answered += 1
        f.write('answered %d\n' % answered)
        f.flush()
