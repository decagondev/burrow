"""census_io.py - the census's socket, asyncio, multiprocessing, data and system
areas.

Part of tests/py/census.py (W29-S01), which runs every area and prints its
line; each function takes a temporary directory it may write in.
Docs: docs/04-plan/waves/WAVE-29-python.md.
"""
import os, sys, time, tempfile, shutil

# The shell the areas run: /bin/sh, or CENSUS_SH where /bin/sh is not a
# POSIX shell (go-busybox.img's /bin/sh is user/sh; python-smoke points this
# at busybox's).
SH = os.environ.get("CENSUS_SH", "/bin/sh")

AREAS = []


def area(fn):
    AREAS.append(fn)
    return fn


@area
def sockets(tmp):
    import socket, threading
    a, b = socket.socketpair()
    a.sendall(b"ping")
    assert b.recv(4) == b"ping"
    path = os.path.join(tmp, "s")
    with socket.socket(socket.AF_UNIX) as srv:
        srv.bind(path)
        srv.listen()
        c = socket.socket(socket.AF_UNIX)
        c.connect(path)
        s, _ = srv.accept()
        c.sendall(b"unix")
        assert s.recv(4) == b"unix"
        s.close(), c.close()
    with socket.create_server(("127.0.0.1", 0)) as srv:
        port = srv.getsockname()[1]
        def serve():
            s, _ = srv.accept()
            s.sendall(s.recv(100).upper())
            s.close()
        t = threading.Thread(target=serve)
        t.start()
        with socket.create_connection(("127.0.0.1", port), timeout=10) as c:
            c.sendall(b"tcp")
            assert c.recv(100) == b"TCP"
        t.join()
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as u1, socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as u2:
        u1.bind(("127.0.0.1", 0))
        u2.sendto(b"udp", u1.getsockname())
        assert u1.recvfrom(10)[0] == b"udp"
    assert socket.getaddrinfo("127.0.0.1", 80, type=socket.SOCK_STREAM)
    assert socket.gethostname()
    a.close(), b.close()


@area
def asyncio_loop(tmp):
    import asyncio

    async def main():
        async def handle(reader, writer):
            writer.write((await reader.readline()).upper())
            await writer.drain()
            writer.close()
        srv = await asyncio.start_server(handle, "127.0.0.1", 0)
        port = srv.sockets[0].getsockname()[1]
        async def client(n):
            r, w = await asyncio.open_connection("127.0.0.1", port)
            w.write(b"hello %d\n" % n)
            await w.drain()
            line = await r.readline()
            w.close()
            return line
        lines = await asyncio.gather(*(client(n) for n in range(8)))
        assert lines == [b"HELLO %d\n" % n for n in range(8)], lines
        srv.close()
        await srv.wait_closed()
        p = await asyncio.create_subprocess_exec(SH, "-c", "echo sub", stdout=asyncio.subprocess.PIPE)
        out, _ = await p.communicate()
        assert out == b"sub\n" and p.returncode == 0
        await asyncio.sleep(0.01)

    asyncio.run(main())


def _square(x):
    return x * x


@area
def multiprocessing_pool(tmp):
    import multiprocessing as mp
    for method in ("forkserver", "fork"):
        ctx = mp.get_context(method)
        with ctx.Pool(2) as pool:
            assert pool.map(_square, range(20)) == [x * x for x in range(20)]
        print(f"census:   {method} pool", flush=True)
        q = ctx.Queue()
        lock = ctx.Lock()
        with lock:
            pass
        p = ctx.Process(target=q.put, args=(method,))
        p.start()
        assert q.get(timeout=30) == method
        p.join()
        assert p.exitcode == 0
        print(f"census:   {method} process", flush=True)


@area
def data(tmp):
    import sqlite3, zlib, hashlib, json, re, struct, pickle, secrets, random, decimal, csv, io, zipfile, tarfile
    db = sqlite3.connect(os.path.join(tmp, "db.sqlite"))
    db.execute("create table t (k integer primary key, v text)")
    db.executemany("insert into t (v) values (?)", [(str(i),) for i in range(1000)])
    db.commit()
    assert db.execute("select count(*), sum(k) from t").fetchone() == (1000, 500500)
    db.close()
    blob = b"burrow " * 10000
    assert zlib.decompress(zlib.compress(blob, 9)) == blob
    assert hashlib.sha256(b"abc").hexdigest().startswith("ba7816bf")
    assert hashlib.sha3_256(b"").hexdigest().startswith("a7ffc6f8")
    assert hashlib.md5(b"").hexdigest() == "d41d8cd98f00b204e9800998ecf8427e"
    assert hashlib.blake2b(b"x").digest_size == 64
    assert json.loads(json.dumps({"a": [1, 2.5, None]})) == {"a": [1, 2.5, None]}
    assert re.fullmatch(r"(\w+)@(\w+)\.org", "py@burrow.org").groups() == ("py", "burrow")
    assert struct.unpack("<IQ", struct.pack("<IQ", 1, 2)) == (1, 2)
    assert pickle.loads(pickle.dumps({1, 2, 3})) == {1, 2, 3}
    assert len(secrets.token_bytes(32)) == 32 and len(os.urandom(16)) == 16
    random.seed(1)
    assert decimal.Decimal("1.1") + decimal.Decimal("2.2") == decimal.Decimal("3.3")
    buf = io.StringIO()
    csv.writer(buf).writerow(["a", "b,c"])
    assert buf.getvalue() == 'a,"b,c"\r\n'
    zpath = os.path.join(tmp, "z.zip")
    with zipfile.ZipFile(zpath, "w", zipfile.ZIP_DEFLATED) as z:
        z.writestr("x.txt", blob)
    with zipfile.ZipFile(zpath) as z:
        assert z.read("x.txt") == blob
    with tarfile.open(os.path.join(tmp, "t.tar.gz"), "w:gz") as t:
        t.add(zpath, arcname="z.zip")


@area
def system(tmp):
    import resource, pwd, grp, platform, locale, getpass
    soft, hard = resource.getrlimit(resource.RLIMIT_NOFILE)
    assert soft > 0
    assert resource.getrusage(resource.RUSAGE_SELF).ru_utime >= 0
    assert os.cpu_count() >= 1 and len(os.sched_getaffinity(0)) >= 1
    assert len(os.getloadavg()) == 3
    assert os.uname().sysname
    assert pwd.getpwuid(os.getuid()).pw_name
    assert grp.getgrgid(os.getgid()).gr_name
    assert platform.machine() == "x86_64"
    assert sys.getfilesystemencoding() == "utf-8"
    assert locale.getpreferredencoding(False).lower().replace("-", "") == "utf8"
    assert os.get_terminal_size if hasattr(os, "get_terminal_size") else True
    assert getpass.getuser()
