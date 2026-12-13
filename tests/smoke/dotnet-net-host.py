#!/usr/bin/env python3
"""dotnet-net-host.py - the host's half of make dotnet-net-smoke (W48-S06):
waits for the Kestrel server built on Burrow, through QEMU's forwarded
ports, to serve <path> over HTTPS (its self-signed certificate must name
burrow-kestrel; no chain is checked) and over HTTP, compares each body's
sha256 with <file>'s, then asks for /dotnetnet-done, which stops the
server. Prints one line per step; exits 1 on any mismatch or timeout.
Talks to 127.0.0.1 only. Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S06).

Usage: dotnet-net-host.py <http-port> <https-port> <path> <file>
"""
import hashlib
import ssl
import sys
import time
import urllib.error
import urllib.request

WAIT_S = 900  # Burrow boots, runs the checks, builds the server on Burrow


def fetch(url, ctx=None, timeout=10):
    """(status, body, peer DER) of url, or None while nothing answers."""
    try:
        with urllib.request.urlopen(url, timeout=timeout, context=ctx) as r:
            der = None
            sock = getattr(r.fp.raw, "_sock", None)
            if hasattr(sock, "getpeercert"):
                der = sock.getpeercert(binary_form=True)
            return r.status, r.read(), der
    except urllib.error.HTTPError as e:
        return e.code, b"", None
    except (OSError, urllib.error.URLError):
        return None


def main():
    port, tlsport, path, local = sys.argv[1], sys.argv[2], sys.argv[3], sys.argv[4]
    want = hashlib.sha256(open(local, "rb").read()).hexdigest()
    ctx = ssl.create_default_context()
    ctx.check_hostname = False
    ctx.verify_mode = ssl.CERT_NONE
    deadline = time.time() + WAIT_S
    got = None
    while time.time() < deadline:
        got = fetch(f"https://127.0.0.1:{tlsport}/{path}", ctx)
        if got and got[0] == 200:
            break
        time.sleep(2)
    if not got or got[0] != 200:
        print(f"dotnet-net-host: FAIL no HTTPS answer for /{path} ({got and got[0]})")
        return 1
    status, body, der = got
    named = der is not None and b"burrow-kestrel" in der
    ok = hashlib.sha256(body).hexdigest() == want and named
    print(f"dotnet-net-host: https /{path} {len(body)} bytes, sha256 {'ok' if ok else 'FAIL'}"
          f", certificate {'names burrow-kestrel' if named else 'FAIL'}")
    plain = fetch(f"http://127.0.0.1:{port}/{path}")
    pok = bool(plain) and plain[0] == 200 and hashlib.sha256(plain[1]).hexdigest() == want
    print(f"dotnet-net-host: http /{path} {'ok' if pok else 'FAIL ' + str(plain and plain[0])}")
    done = fetch(f"http://127.0.0.1:{port}/dotnetnet-done")
    print(f"dotnet-net-host: done {done and done[0]}")
    return 0 if ok and pok else 1


if __name__ == "__main__":
    sys.exit(main())
