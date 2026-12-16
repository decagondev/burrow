#!/usr/bin/env python3
# pty.py - W51-S04: btop on a pseudo-terminal as a login runs it (TERM=linux,
# 30x100), for the census on the host and as a check: a busy loop (yes) is
# started, btop shows its process list filtered to it (-f yes), the process
# is selected and killed from btop with k and Enter, and the loop is gone;
# then q. Once in tty mode (-t, 16 colours) and once with UTF-8 graphs.
# Prints "bt: ..." lines; any check that fails prints FAIL. Never leaves
# btop or yes running: every child is killed on the way out.
# Docs: docs/04-plan/waves/WAVE-51-quality-of-life.md (S04).
#
# Usage: pty.py <bin-dir with btop> <work-dir>
import fcntl, os, select, signal, struct, subprocess, sys, termios, time

def read_for(fd, seconds):
    got = b""
    while True:
        r, _, _ = select.select([fd], [], [], seconds)
        if not r:
            return got
        try:
            chunk = os.read(fd, 65536)
        except OSError:
            return got
        if not chunk:
            return got
        got += chunk

def read_until(fd, want, seconds):
    got, deadline = b"", time.time() + seconds
    while want not in got and time.time() < deadline:
        got += read_for(fd, 0.2)
    return got

def drain(fd, seconds):
    """Read for `seconds` exactly: btop redraws more often than it is quiet."""
    read_until(fd, b"\0never drawn\0", seconds)

def check(name, ok):
    print("bt:", name, "ok" if ok else "FAIL", flush=True)
    return ok

def run(bindir, work, mode):
    busy = subprocess.Popen(["yes"], stdout=subprocess.DEVNULL)
    env = {"TERM": "linux", "HOME": work, "PATH": "/usr/bin:/bin", "LANG": "C.UTF-8"}
    argv = [bindir + "/btop", "-f", "yes", "-u", "500"] + (["-t"] if mode == "tty" else ["--force-utf"])
    pid, fd = os.forkpty()
    if pid == 0:
        os.chdir(work)
        os.execve(argv[0], argv, env)
    fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", 30, 100, 0, 0))
    os.kill(pid, signal.SIGWINCH)
    try:
        shown = read_until(fd, str(busy.pid).encode(), 15)
        check(mode + " shows the busy loop", str(busy.pid).encode() in shown)
        drain(fd, 1.5)            # a refresh or two: the list settles
        os.write(fd, b"\x1b[B")   # down: select the first process
        drain(fd, 1.0)
        os.write(fd, b"k")        # kill: a dialog asks
        drain(fd, 1.0)
        os.write(fd, b"\r")       # Enter: SIGTERM
        deadline = time.time() + 10
        while busy.poll() is None and time.time() < deadline:
            read_for(fd, 0.2)
        check(mode + " killed it", busy.poll() is not None)
        os.write(fd, b"q")
        deadline = time.time() + 5
        while time.time() < deadline:
            read_for(fd, 0.1)
            done, _ = os.waitpid(pid, os.WNOHANG)
            if done:
                pid = 0
                break
        check(mode + " quit", pid == 0)
    finally:
        if busy.poll() is None:
            busy.kill()
        if pid:
            os.kill(pid, signal.SIGKILL)
            os.waitpid(pid, 0)

if __name__ == "__main__":
    for mode in ("tty", "utf"):
        run(sys.argv[1], sys.argv[2], mode)
    print("bt: pty done", flush=True)
