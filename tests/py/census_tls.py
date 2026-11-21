"""census_tls.py - the census's TLS run (W29-S04): `census.py tls` runs these
areas instead of the others. OpenSSL behind ssl and hashlib: a TLS 1.3 and
a TLS 1.2 connection over loopback, both ends in this process with
census-tls.pem (a test certificate for localhost), a refused handshake, and
hashlib's OpenSSL digests and key derivations. Each function takes a
temporary directory it may write in. Never needs the network.
Docs: docs/04-plan/waves/WAVE-29-python.md.
"""
import os

PEM = os.path.join(os.path.dirname(os.path.abspath(__file__)), "census-tls.pem")
AREAS = []


def area(fn):
    AREAS.append(fn)
    return fn


def _serve_once(ssl, socket, threading, server_ctx):
    """A listening socket and a thread that answers one TLS connection by
    echoing what it reads, upper-cased."""
    ls = socket.create_server(("127.0.0.1", 0))
    errors = []

    def run():
        conn, _ = ls.accept()
        try:
            with server_ctx.wrap_socket(conn, server_side=True) as s:
                s.sendall(s.recv(1024).upper())
        except (ssl.SSLError, OSError) as e:
            errors.append(e)
    t = threading.Thread(target=run)
    t.start()
    return ls, t, errors


@area
def tls(tmp):
    import socket, ssl, threading
    server_ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    server_ctx.load_cert_chain(PEM)
    for version in (ssl.TLSVersion.TLSv1_3, ssl.TLSVersion.TLSv1_2):
        client_ctx = ssl.create_default_context(cafile=PEM)
        client_ctx.maximum_version = version
        ls, t, errors = _serve_once(ssl, socket, threading, server_ctx)
        with socket.create_connection(ls.getsockname()) as raw:
            with client_ctx.wrap_socket(raw, server_hostname="localhost") as s:
                assert s.version() == ("TLSv1.3" if version == ssl.TLSVersion.TLSv1_3 else "TLSv1.2"), s.version()
                assert s.getpeercert()["subject"] == ((("commonName", "localhost"),),)
                s.sendall(b"burrow")
                assert s.recv(1024) == b"BURROW"
        t.join()
        ls.close()
        assert not errors, errors
    # a client that trusts nothing it was not given refuses the certificate
    ls, t, errors = _serve_once(ssl, socket, threading, server_ctx)
    with socket.create_connection(ls.getsockname()) as raw:
        try:
            ssl.SSLContext(ssl.PROTOCOL_TLS_CLIENT).wrap_socket(raw, server_hostname="localhost")
            raise AssertionError("an unknown certificate was accepted")
        except ssl.SSLCertVerificationError:
            pass
    t.join()
    ls.close()


@area
def hashlib_openssl(tmp):
    import hashlib, _hashlib, hmac
    assert _hashlib.openssl_sha512(b"").hexdigest().startswith("cf83e135")
    assert hashlib.new("sha512_256", b"abc").hexdigest().startswith("53048e26")
    assert hashlib.pbkdf2_hmac("sha256", b"pw", b"salt", 1000).hex().startswith("0a382535")
    assert len(hashlib.scrypt(b"pw", salt=b"salt", n=16, r=8, p=1)) == 64
    assert hmac.new(b"k", b"m", "sha256").hexdigest() == hmac.digest(b"k", b"m", "sha256").hex()
    assert "sha3_256" in hashlib.algorithms_available
