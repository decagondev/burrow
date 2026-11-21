"""proc_check.py - processes from Python on Burrow (W29-S05, make python-smoke).

multiprocessing.Pool over every CPU with each start method (fork,
forkserver, which is 3.14's default on Linux, and spawn), work that is
spread across the workers (each task sleeps 5 ms and returns its pid, and
more than one pid must answer), a Queue, a Lock and shared memory between
processes, concurrent.futures with a process pool and a thread pool, and os.register_at_fork's three hooks
around a fork. Prints "pyproc: <check> ok" for each and "pyproc: all ok"
at the end; any failure raises with a traceback and exit status 1. Runs the
same on the host's Linux. Never writes outside a temporary directory.
Docs: docs/04-plan/waves/WAVE-29-python.md.
"""
import concurrent.futures
import multiprocessing as mp
import os
import struct
import sys
import threading
import time
from multiprocessing import shared_memory

CPUS = len(os.sched_getaffinity(0))


def square_pid(x):
    time.sleep(0.005)  # long enough that an idle worker takes the next task
    return x * x, os.getpid()


def pools():
    for method in ("fork", "forkserver", "spawn"):
        ctx = mp.get_context(method)
        with ctx.Pool(CPUS) as pool:
            got = pool.map(square_pid, range(200), chunksize=1)
        assert [v for v, _ in got] == [x * x for x in range(200)], method
        pids = {p for _, p in got}
        assert os.getpid() not in pids, method
        assert CPUS == 1 or len(pids) > 1, f"{method}: one worker did all the work"
        print(f"pyproc: pool {method} on {CPUS} CPUs ({len(pids)} workers answered) ok", flush=True)


def add_under_lock(lock, name, queue, n):
    shm = shared_memory.SharedMemory(name)
    for _ in range(n):
        with lock:  # a read and a write: racy without the lock
            v, = struct.unpack_from("i", shm.buf)
            struct.pack_into("i", shm.buf, 0, v + 1)
    shm.close()
    queue.put(os.getpid())


def shared():
    # a counter in shared memory (/dev/shm; multiprocessing.Value needs
    # ctypes, which the static build has not: WAVE-29's "not in this wave")
    ctx = mp.get_context("forkserver")
    shm = shared_memory.SharedMemory(create=True, size=4)
    try:
        lock, queue = ctx.Lock(), ctx.Queue()
        procs = [ctx.Process(target=add_under_lock, args=(lock, shm.name, queue, 500)) for _ in range(4)]
        for p in procs:
            p.start()
        pids = {queue.get(timeout=120) for _ in procs}
        for p in procs:
            p.join()
            assert p.exitcode == 0, p.exitcode
        total, = struct.unpack_from("i", shm.buf)
        assert total == 2000, total
        assert pids == {p.pid for p in procs}
    finally:
        shm.close()
        shm.unlink()
    print("pyproc: lock, shared memory and queue ok", flush=True)


def futures():
    with concurrent.futures.ProcessPoolExecutor(CPUS) as ex:
        assert list(ex.map(pow, range(50), [3] * 50)) == [x ** 3 for x in range(50)]
    with concurrent.futures.ThreadPoolExecutor(8) as ex:
        names = set(ex.map(lambda _: threading.current_thread().name, range(64)))
    assert len(names) >= 1
    print("pyproc: concurrent.futures processes and threads ok", flush=True)


def at_fork():
    seen = []
    os.register_at_fork(before=lambda: seen.append("before"),
                        after_in_parent=lambda: seen.append("parent"),
                        after_in_child=lambda: os.write(w, b"child"))
    r, w = os.pipe()
    pid = os.fork()
    if pid == 0:
        os._exit(0)
    os.close(w)
    got = os.read(r, 16)
    _, status = os.waitpid(pid, 0)
    assert os.waitstatus_to_exitcode(status) == 0
    assert got == b"child", got
    assert seen == ["before", "parent"], seen
    print("pyproc: register_at_fork ok", flush=True)


if __name__ == "__main__":
    pools()
    shared()
    futures()
    at_fork()
    print("pyproc: all ok")
    sys.exit(0)
