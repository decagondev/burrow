#!/usr/bin/env python3
"""gdb-remote.py - the host's side of make gdb-smoke (W35-S06): the host's
own gdb debugs crash (the host-built copy on the GDBTESTS disk, so gdb has
the very file gdbserver runs) on Burrow through gdbserver over QEMU's
hostfwd. It waits for gdbserver's "Listening on port" line in the boot's
serial log (a probe of the port would be the one connection gdbserver
takes, and QEMU's user network answers a connect itself anyway), then runs
gdb -batch with "target remote" and tests/gdb/remote.gdb, and wants the
breakpoint in inner, the frames, the value and the SIGSEGV. Prints its
output as "gr: " lines and "GDB REMOTE PASS" or "... FAIL" (exit 1).

Usage: gdb-remote.py <host-port> <serial-log> <crash> <remote.gdb>
"""
import os
import subprocess
import sys
import time

WAIT_S = 900  # the boot's steps before gdbserver listens
POLL_S = 1
WANT = [
    "Breakpoint 1, inner (depth=2) at crash.c:16",
    "#1  0x",  # outer's frame, its address masked below
    "in outer (depth=1) at crash.c:18",
    "$1 = 2",
    "Program received signal SIGSEGV",
]


def listening(log):
    try:
        with open(log, errors="replace") as f:
            return any("Listening on port" in line for line in f)
    except OSError:
        return False


def main():
    port, log = sys.argv[1:3]
    crash, script = os.path.abspath(sys.argv[3]), os.path.abspath(sys.argv[4])  # gdb runs in crash's folder
    end = time.time() + WAIT_S
    while not listening(log):
        if time.time() > end:
            print("GDB REMOTE FAIL: gdbserver never listened (no line in %s)" % log)
            return 1
        time.sleep(POLL_S)
    cmd = ["gdb", "-nx", "-batch", "-ex", "set pagination off", "-ex", "target remote 127.0.0.1:%s" % port,
           "-x", script, crash]
    out = subprocess.run(cmd, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, stdin=subprocess.DEVNULL,
                         text=True, timeout=120, cwd=os.path.dirname(crash)).stdout
    for line in out.splitlines():
        print("gr: " + line)
    missing = [w for w in WANT if w not in out]
    if missing:
        print("GDB REMOTE FAIL: the host's gdb did not print %s" % missing)
        return 1
    print("GDB REMOTE PASS (the host's gdb stopped crash on Burrow at inner, saw its frames and its SIGSEGV)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
