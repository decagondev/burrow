"""census_os.py - the census's file, process, thread, signal, waiting, memory, lock,
terminal and clock areas.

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
def files(tmp):
    import pathlib, glob, stat
    p = pathlib.Path(tmp, "a.txt")
    p.write_text("hello\n" * 100)
    with open(p, "r+b") as f:
        f.seek(6)
        assert f.read(5) == b"hello"
        f.truncate(60)
        os.fsync(f.fileno())
    assert p.stat().st_size == 60
    os.rename(p, os.path.join(tmp, "b.txt"))
    os.replace(os.path.join(tmp, "b.txt"), os.path.join(tmp, "c.txt"))
    os.symlink("c.txt", os.path.join(tmp, "l"))
    assert os.readlink(os.path.join(tmp, "l")) == "c.txt"
    os.link(os.path.join(tmp, "c.txt"), os.path.join(tmp, "h"))
    assert os.stat(os.path.join(tmp, "h")).st_nlink == 2
    os.chmod(os.path.join(tmp, "c.txt"), 0o600)
    assert stat.S_IMODE(os.stat(os.path.join(tmp, "c.txt")).st_mode) == 0o600
    os.utime(os.path.join(tmp, "c.txt"), (1_000_000_000, 1_000_000_000))
    assert int(os.stat(os.path.join(tmp, "c.txt")).st_mtime) == 1_000_000_000
    os.makedirs(os.path.join(tmp, "d/e/f"))
    shutil.copytree(os.path.join(tmp, "d"), os.path.join(tmp, "d2"))
    shutil.rmtree(os.path.join(tmp, "d2"))
    assert sorted(e.name for e in os.scandir(tmp)) == ["c.txt", "d", "h", "l"]
    assert glob.glob(os.path.join(tmp, "*.txt")) == [os.path.join(tmp, "c.txt")]
    with tempfile.NamedTemporaryFile(dir=tmp) as t:
        t.write(b"x")
        t.flush()
    fd = os.open(tmp, os.O_RDONLY | os.O_DIRECTORY)
    assert os.stat("c.txt", dir_fd=fd).st_size == 60
    os.close(fd)


@area
def processes(tmp):
    import subprocess
    r = subprocess.run([SH, "-c", "echo out; echo err >&2; exit 3"], capture_output=True)
    assert (r.returncode, r.stdout, r.stderr) == (3, b"out\n", b"err\n"), r
    r = subprocess.run([SH, "-c", "cat"], input=b"piped" * 1000, capture_output=True)
    assert r.stdout == b"piped" * 1000
    pid = os.fork()
    if pid == 0:
        os._exit(7)
    _, status = os.waitpid(pid, 0)
    assert os.waitstatus_to_exitcode(status) == 7
    pid = os.posix_spawn(SH, ["sh", "-c", "exit 5"], os.environ)
    assert os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1]) == 5
    assert os.getppid() > 0 and os.getpid() > 0


@area
def threads(tmp):
    import threading, queue
    from concurrent.futures import ThreadPoolExecutor
    q = queue.Queue()
    done = threading.Event()
    cond = threading.Condition()
    total = []

    def worker(n):
        for i in range(1000):
            q.put(n * 1000 + i)

    ts = [threading.Thread(target=worker, args=(n,)) for n in range(4)]
    for t in ts:
        t.start()
    for t in ts:
        t.join()
    while not q.empty():
        total.append(q.get())
    assert sorted(total) == list(range(4000))
    with ThreadPoolExecutor(4) as ex:
        assert list(ex.map(lambda x: x * x, range(100))) == [x * x for x in range(100)]
    timer = threading.Timer(0.05, done.set)
    timer.start()
    assert done.wait(5)
    with cond:
        assert not cond.wait(0.01)
    local = threading.local()
    local.x = 1
    assert threading.active_count() >= 1


@area
def signals(tmp):
    import signal
    got = []
    old = signal.signal(signal.SIGUSR1, lambda s, f: got.append(s))
    os.kill(os.getpid(), signal.SIGUSR1)
    assert got == [signal.SIGUSR1]
    signal.signal(signal.SIGALRM, lambda s, f: got.append(s))
    signal.setitimer(signal.ITIMER_REAL, 0.05)
    t0 = time.monotonic()
    while len(got) < 2 and time.monotonic() - t0 < 5:
        time.sleep(0.01)
    assert got[-1] == signal.SIGALRM
    signal.pthread_sigmask(signal.SIG_BLOCK, [signal.SIGUSR2])
    os.kill(os.getpid(), signal.SIGUSR2)
    assert signal.SIGUSR2 in signal.sigpending()
    assert signal.sigtimedwait([signal.SIGUSR2], 1).si_signo == signal.SIGUSR2
    signal.pthread_sigmask(signal.SIG_UNBLOCK, [signal.SIGUSR2])
    signal.signal(signal.SIGUSR1, old)


@area
def waiting(tmp):
    import select, selectors
    r, w = os.pipe2(os.O_CLOEXEC)
    os.set_blocking(r, False)
    os.write(w, b"x")
    assert select.select([r], [], [], 1)[0] == [r]
    p = select.poll()
    p.register(r, select.POLLIN)
    assert p.poll(1000)
    e = select.epoll()
    e.register(r, select.EPOLLIN)
    assert e.poll(1)
    e.close()
    with selectors.DefaultSelector() as sel:
        sel.register(r, selectors.EVENT_READ)
        assert sel.select(1)
    assert os.read(r, 10) == b"x"
    try:
        os.read(r, 10)
        raise AssertionError("a non-blocking read of an empty pipe returned")
    except BlockingIOError:
        pass
    efd = os.eventfd(0)
    os.eventfd_write(efd, 3)
    assert os.eventfd_read(efd) == 3
    for fd in (r, w, efd):
        os.close(fd)


@area
def memory_maps(tmp):
    import mmap
    m = mmap.mmap(-1, 1 << 20)
    m[0:5] = b"hello"
    assert m[0:5] == b"hello"
    m.close()
    path = os.path.join(tmp, "m")
    with open(path, "wb") as f:
        f.write(b"\0" * 8192)
    with open(path, "rb") as f, mmap.mmap(f.fileno(), 0, access=mmap.ACCESS_READ) as r:
        assert r[:4] == b"\0\0\0\0"
    with open(path, "r+b") as f, mmap.mmap(f.fileno(), 0, access=mmap.ACCESS_COPY) as c:
        c[0:3] = b"abc"
        assert c[0:3] == b"abc"


@area
def locks_and_terminals(tmp):
    import fcntl, pty, termios, tty
    path = os.path.join(tmp, "lock")
    with open(path, "w") as f:
        fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
        fcntl.lockf(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
        assert fcntl.fcntl(f, fcntl.F_GETFL) & os.O_ACCMODE == os.O_WRONLY
        fcntl.flock(f, fcntl.LOCK_UN)
    master, slave = pty.openpty()
    attrs = termios.tcgetattr(slave)
    tty.setraw(slave)
    termios.tcsetattr(slave, termios.TCSANOW, attrs)
    assert os.isatty(slave) and os.ttyname(slave).startswith("/dev/pts/")
    os.write(slave, b"through the pty\n")
    assert b"through the pty" in os.read(master, 100)
    os.close(master), os.close(slave)


@area
def clocks(tmp):
    import datetime, calendar
    t = time.time()
    assert t > 1_600_000_000
    m = time.monotonic()
    time.sleep(0.02)
    assert time.monotonic() - m >= 0.015
    assert time.process_time() >= 0 and time.thread_time() >= 0
    assert time.clock_gettime(time.CLOCK_MONOTONIC) > 0
    assert time.localtime().tm_year >= 2020
    assert datetime.datetime.now().year >= 2020
    assert calendar.isleap(2028)
    assert time.strftime("%Y", time.gmtime(0)) == "1970"
