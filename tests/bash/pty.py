#!/usr/bin/env python3
# pty.py - W46-S01: bash interactive on a pseudo-terminal, as a login gets
# it (TERM=linux, 24x80), for the census on the host
# (tests/regression/census-bash.sh): job control (a sleep stopped with
# Ctrl-Z, jobs, bg, fg, Ctrl-C), Tab completion of a file name, history
# (the Up arrow, then history -w read back by a second shell), and
# process substitution typed at the prompt. bash-smoke types the same on
# Burrow's console (tests/smoke/keys/bash.keys). Prints "bx: ..." lines;
# any check that fails prints FAIL. Never leaves bash running: the child is
# killed on the way out.
# Docs: docs/04-plan/waves/WAVE-46-bash-gnu.md (S01).
#
# Usage: pty.py <bash> <work-dir>
import fcntl, os, select, signal, struct, sys, termios, time

PROMPT = b"P> "

def read_for(fd, seconds):
    """Read what bash prints until it has been quiet for `seconds`."""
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

def spawn(argv, env, cwd):
    pid, fd = os.forkpty()
    if pid == 0:
        os.chdir(cwd)
        os.execve(argv[0], argv, env)
    fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", 24, 80, 0, 0))
    return pid, fd

def reap(pid, fd, seconds):
    deadline = time.time() + seconds
    while time.time() < deadline:
        read_for(fd, 0.1)
        done, status = os.waitpid(pid, os.WNOHANG)
        if done:
            return status
    os.kill(pid, signal.SIGKILL)
    os.waitpid(pid, 0)
    return None

def check(name, ok):
    print("bx:", name, "ok" if ok else "FAIL", flush=True)
    return ok

def say(fd, line, want, seconds=5):
    """Type a line, Enter, and read until `want` and the next prompt."""
    os.write(fd, line + b"\r")
    got = read_until(fd, want, seconds)
    return got + read_until(fd, PROMPT, 2)

def shell(bash, work):
    env = {"TERM": "linux", "HOME": work, "PATH": "/usr/bin:/bin", "LANG": "C",
           "PS1": "P> ", "HISTFILE": os.path.join(work, "hist")}
    return spawn([bash, "--norc", "--noprofile", "-i"], env, work)

def main():
    bash, work = os.path.abspath(sys.argv[1]), sys.argv[2]  # the shell starts in work
    open(os.path.join(work, "burrowfile-alpha"), "w").close()
    pid, fd = shell(bash, work)
    try:
        check("prompt", PROMPT in read_until(fd, PROMPT, 10))
        os.write(fd, b"sleep 30\r")
        read_for(fd, 0.5)
        os.write(fd, b"\x1a")  # Ctrl-Z
        check("ctrl-z", b"Stopped" in read_until(fd, b"Stopped", 5))
        read_until(fd, PROMPT, 2)
        check("jobs", b"Stopped" in say(fd, b"jobs", b"sleep 30"))
        check("bg", b"sleep 30 &" in say(fd, b"bg", b"sleep 30 &"))
        check("jobs-running", b"Running" in say(fd, b"jobs", b"Running"))
        os.write(fd, b"fg\r")
        read_until(fd, b"sleep 30", 3)
        read_for(fd, 0.5)
        os.write(fd, b"\x03")  # Ctrl-C
        check("ctrl-c", PROMPT in read_until(fd, PROMPT, 5))
        check("fg-status", b"st=130" in say(fd, b"echo st=$?", b"st=130"))
        os.write(fd, b"echo burrowf\t")
        got = read_until(fd, b"burrowfile-alpha", 3)
        os.write(fd, b"\r")
        check("tab-complete", b"burrowfile-alpha" in got + read_until(fd, PROMPT, 2))
        say(fd, b"echo hist-one", b"hist-one")
        os.write(fd, b"\x1b[A\r")  # Up, Enter: the line again
        check("history-up", b"hist-one" in read_until(fd, PROMPT, 3))
        check("psub-typed", b"psub-typed" in say(fd, b"cat <(echo psub-''typed)", b"psub-typed"))
        say(fd, b"history -w", PROMPT)
        os.write(fd, b"exit\r")
        check("exit", reap(pid, fd, 5) == 0)
        pid, fd = shell(bash, work)
        read_until(fd, PROMPT, 10)
        check("history-file", b"echo hist-one" in say(fd, b"history | grep hist-o''ne", b"echo hist-one"))
        os.write(fd, b"exit\r")
        reap(pid, fd, 5)
        print("bx: pty done", flush=True)
    finally:
        try:
            os.kill(pid, signal.SIGKILL)
        except ProcessLookupError:
            pass

main()
