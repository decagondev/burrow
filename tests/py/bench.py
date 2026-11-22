"""bench.py - Python's speed on Burrow beside the host's (W29-S06, make
python-bench).

Run with the same static python3 on Burrow (go-busybox.img, the PYDATA and
PYTESTS disks) and on the host (build/python-root): start-up (python3 -c
pass, the best of a few runs), a pure-Python loop of calls, attributes and
arithmetic (a pystone-like workload), json's dumps and loads and re's
findall in MB/s, and multiprocessing's speed-up: the same CPU-bound tasks
on a pool of one worker and on a pool of one per CPU (at most four).
Prints one "pybench: <name> <value> <unit>" line each and "pybench: done";
tests/smoke/python-budgets.py compares the two runs. Writes nothing.
Docs: docs/04-plan/waves/WAVE-29-python.md.
"""
import json
import multiprocessing as mp
import os
import re
import subprocess
import sys
import time

STARTUP_RUNS = 5
LOOP_ROUNDS = 200000
JSON_ROUNDS = 20
RE_ROUNDS = 20
POOL_TASKS = 16
POOL_LOOPS = 200000
MAX_WORKERS = 4


def best_ms(fn, runs):
    best = None
    for _ in range(runs):
        t = time.perf_counter()
        fn()
        ms = (time.perf_counter() - t) * 1000
        best = ms if best is None else min(best, ms)
    return best


def startup():
    return best_ms(lambda: subprocess.run([sys.executable, "-c", "pass"], check=True), STARTUP_RUNS)


class Record:
    __slots__ = ("value", "next")

    def __init__(self, value, nxt):
        self.value = value
        self.next = nxt


def step(r, i):
    return Record(r.value + i % 3, r)


def loop():
    def work():
        r = Record(0, None)
        for i in range(LOOP_ROUNDS):
            r = step(r, i)
            if r.next is not None and r.next.next is not None:
                r.next = r.next.next.next
        return r.value
    return best_ms(work, 3)


def sample():
    return [{"id": i, "name": "burrow-%d" % i, "tags": ["a", "b", str(i)], "score": i / 7.0,
             "ok": i % 2 == 0, "nested": {"x": i, "y": [i, i * 2]}} for i in range(2000)]


def mb_per_s(nbytes, ms):
    return nbytes / (1 << 20) / (ms / 1000)


def json_rate():
    data = sample()
    text = json.dumps(data)
    def work():
        for _ in range(JSON_ROUNDS):
            json.loads(json.dumps(data))
    return mb_per_s(len(text) * JSON_ROUNDS * 2, best_ms(work, 3))


def re_rate():
    text = json.dumps(sample())
    pattern = re.compile(r'"name": "(burrow-\d+)"|(\d+\.\d+)')
    def work():
        for _ in range(RE_ROUNDS):
            pattern.findall(text)
    return mb_per_s(len(text) * RE_ROUNDS, best_ms(work, 3))


def spin(n):
    total = 0
    for i in range(POOL_LOOPS):
        total += (i ^ n) & 7
    return total


def pool_ms(workers):
    with mp.Pool(workers) as p:
        p.map(spin, range(workers))  # the workers start before the clock
        t = time.perf_counter()
        p.map(spin, range(POOL_TASKS), chunksize=1)
        return (time.perf_counter() - t) * 1000


def main():
    cpus = min(MAX_WORKERS, len(os.sched_getaffinity(0)))
    print("pybench: startup %.1f ms" % startup(), flush=True)
    print("pybench: loop %.1f ms" % loop(), flush=True)
    print("pybench: json %.2f MB/s" % json_rate(), flush=True)
    print("pybench: re %.2f MB/s" % re_rate(), flush=True)
    one, many = pool_ms(1), pool_ms(cpus)
    print("pybench: pool1 %.1f ms" % one, flush=True)
    print("pybench: pool%d %.1f ms" % (cpus, many), flush=True)
    print("pybench: speedup %.2f x on %d CPUs" % (one / many, cpus), flush=True)
    print("pybench: done", flush=True)


if __name__ == "__main__":
    main()
