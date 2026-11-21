"""net_check.py - Python on Burrow's network (W29-S04, make python-net-smoke):
urllib over HTTP and HTTPS from the host's servers (tests/smoke/net-smoke.sh:
an http.server and a TLS server whose certificate, for "host", is its own
test CA), TLS refusals (another name, an unknown CA), OpenSSL behind ssl and
hashlib, an asyncio echo server with many clients at once over TCP and over
a Unix socket, and getaddrinfo through /etc/hosts and the resolver. Prints
"pynet: <check> ok" per check and exits 1 at the first that fails.
Never needs the internet: the DNS check only asks that a name under
.invalid fails cleanly. Docs: docs/04-plan/waves/WAVE-29-python.md.

Usage: python3 net_check.py <http-port> <tls-port> <md5 of big.bin>
"""
import asyncio
import hashlib
import os
import socket
import ssl
import sys
import time
import urllib.error
import urllib.request

CLIENTS = 64
MESSAGE_BYTES = 4096
DNS_LIMIT_S = 30


def check(name, cond, detail=""):
    if not cond:
        sys.exit(f"pynet: {name} FAILED {detail}")
    print(f"pynet: {name} ok", flush=True)


def get(url, ctx=None):
    with urllib.request.urlopen(url, timeout=30, context=ctx) as r:
        return r.read()


def refused(url, ctx):
    """The certificate error urllib raised for url, or None if it was not refused."""
    try:
        get(url, ctx)
    except urllib.error.URLError as e:
        return e.reason if isinstance(e.reason, ssl.SSLCertVerificationError) else None
    return None


def http_and_tls(port, tls, md5):
    hello = get(f"http://host:{port}/hello.txt")
    check("http", hello == b"burrow fetched this from the host\n", repr(hello))
    check("http big file", hashlib.md5(get(f"http://host:{port}/big.bin")).hexdigest() == md5)
    check("openssl", ssl.OPENSSL_VERSION.startswith("OpenSSL 3.5.9"), ssl.OPENSSL_VERSION)
    import _hashlib
    check("hashlib from openssl", _hashlib.openssl_sha256(b"abc").hexdigest().startswith("ba7816bf"))
    paths = ssl.get_default_verify_paths()
    roots = ssl.create_default_context()
    check("default roots", paths.openssl_cafile == "/opt/python/ssl/cert.pem"
          and roots.cert_store_stats()["x509_ca"] > 100, f"{paths} {roots.cert_store_stats()}")
    ca = get(f"http://host:{port}/ca.pem")
    with open("/tmp/pynet-ca.pem", "wb") as f:
        f.write(ca)
    ctx = ssl.create_default_context(cafile="/tmp/pynet-ca.pem")
    check("https", get(f"https://host:{tls}/hello.txt", ctx) == hello)
    data = get(f"https://host:{tls}/big.bin", ctx)
    check("https big file", hashlib.md5(data).hexdigest() == md5)
    why = refused(f"https://10.0.2.2:{tls}/hello.txt", ctx)
    check("another name refused", why is not None, "it was accepted")
    why = refused(f"https://host:{tls}/hello.txt", roots)
    check("unknown ca refused", why is not None, "it was accepted")


async def echo(reader, writer):
    while data := await reader.read(MESSAGE_BYTES):
        writer.write(data)
        await writer.drain()
    writer.close()


async def clients(connect):
    async def one(i):
        reader, writer = await connect()
        msg = bytes([i % 256]) * MESSAGE_BYTES
        writer.write(msg)
        await writer.drain()
        got = await reader.readexactly(len(msg))
        writer.close()
        await writer.wait_closed()
        return got == msg
    return sum(await asyncio.gather(*(one(i) for i in range(CLIENTS))))


async def echo_servers():
    tcp = await asyncio.start_server(echo, "127.0.0.1", 0)
    port = tcp.sockets[0].getsockname()[1]
    good = await clients(lambda: asyncio.open_connection("127.0.0.1", port))
    check(f"asyncio tcp {CLIENTS} clients", good == CLIENTS, f"{good} echoed")
    path = "/tmp/pynet.sock"
    if os.path.exists(path):
        os.unlink(path)
    unix = await asyncio.start_unix_server(echo, path)
    good = await clients(lambda: asyncio.open_unix_connection(path))
    check(f"asyncio unix {CLIENTS} clients", good == CLIENTS, f"{good} echoed")
    tcp.close()
    unix.close()


def names():
    host = {a[4][0] for a in socket.getaddrinfo("host", 80, socket.AF_INET, socket.SOCK_STREAM)}
    check("getaddrinfo hosts", host == {"10.0.2.2"}, str(host))
    local = {a[4][0] for a in socket.getaddrinfo("localhost", 80, socket.AF_INET)}
    check("getaddrinfo localhost", local == {"127.0.0.1"}, str(local))
    with open("/etc/resolv.conf") as f:
        servers = [ln.split()[1] for ln in f if ln.startswith("nameserver")]
    check("resolver", servers == ["10.0.2.3"], str(servers))
    start = time.monotonic()
    try:
        socket.getaddrinfo("burrow-check.invalid", 80)
        answered = True
    except socket.gaierror:
        answered = False
    took = time.monotonic() - start
    check("dns", not answered and took < DNS_LIMIT_S, f"answered {answered} in {took:.1f} s")


def main():
    port, tls, md5 = int(sys.argv[1]), int(sys.argv[2]), sys.argv[3]
    http_and_tls(port, tls, md5)
    asyncio.run(echo_servers())
    names()
    print("pynet: all ok", flush=True)


if __name__ == "__main__":
    main()
