#!/usr/bin/env python3
"""tether-sink.py - the host's end of make tether-bench's uploads (W42-S07).

Listens on 127.0.0.1:<port> and takes <count> connections one after
another. Each sends <bytes> bytes (busybox nc on Burrow, fed by dd); the
sink reads exactly that many, closes the connection (so nc sees the end
and exits) and prints the time from the first byte to the last as
"tether-sink: N bytes in M ms (X MB/s)". A connection that sends nothing
(a check that the sink listens) is not counted. Never writes a file.

Usage: tether-sink.py <port> <bytes> <count>
"""
import socket
import sys
import time


def main():
    port, size, count = int(sys.argv[1]), int(sys.argv[2]), int(sys.argv[3])
    srv = socket.socket()
    srv.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    srv.bind(("127.0.0.1", port))
    srv.listen(1)
    srv.settimeout(600)
    done = 0
    while done < count:
        conn, _ = srv.accept()
        conn.settimeout(120)
        got, start = 0, None
        while got < size:
            data = conn.recv(1 << 16)
            if not data:
                break
            if start is None:
                start = time.monotonic()
            got += len(data)
        ms = max(1, int((time.monotonic() - (start or time.monotonic())) * 1000))
        conn.close()
        if not got:
            continue  # tether-bench.sh's check that the sink listens
        done += 1
        print("tether-sink: %d bytes in %d ms (%.2f MB/s)" % (got, ms, got / 1e6 / (ms / 1000)), flush=True)


if __name__ == "__main__":
    main()
