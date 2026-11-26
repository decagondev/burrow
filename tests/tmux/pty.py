#!/usr/bin/env python3
# pty.py - W34-S06: tmux and fzf on pseudo-terminals, as a login or st runs
# them (TERM=linux, 24x80), for the census on the host and as a check:
#   tmux: a session on its own socket in <work> (-f /dev/null: no user
#         config), the window split (C-b %), a command run in each pane, the
#         client detached (C-b d), `tmux ls` sees the session, a second
#         client attaches again and finds the panes' output, kill-server;
#   fzf:  three names on its standard input, "bur" typed, Enter: the name it
#         prints is the one picked;
#   less: (W34-S07, git's pager) a 60-line file shown, a page down, q.
# Prints "tx: ..." lines; any check that fails prints FAIL. It must never
# leave tmux or fzf running: every child is killed on the way out.
# Docs: docs/04-plan/waves/WAVE-34-dev-tools.md (S06).
#
# Usage: pty.py <bin-dir with tmux and fzf> <work-dir> [shell]
import fcntl, os, select, signal, struct, subprocess, sys, termios, time

def read_for(fd, seconds):
    """Read what the program draws until it has been quiet for `seconds`."""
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
    """Read until `want` has been drawn or `seconds` pass."""
    got, deadline = b"", time.time() + seconds
    while want not in got and time.time() < deadline:
        got += read_for(fd, 0.2)
    return got

def spawn(argv, env):
    pid, fd = os.forkpty()
    if pid == 0:
        os.execve(argv[0], argv, env)
    fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", 24, 80, 0, 0))
    return pid, fd

def reap(pid, fd, seconds):
    """Wait for pid to exit while draining fd; kill it if it does not."""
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
    print("tx:", name, "ok" if ok else "FAIL", flush=True)
    return ok

def run_tmux(tmux, work, shell):
    sock = os.path.join(work, "sock")
    env = {"TERM": "linux", "HOME": work, "SHELL": shell, "PATH": "/usr/bin:/bin", "LANG": "C.UTF-8"}
    base = [tmux, "-S", sock, "-f", "/dev/null"]
    pid, fd = spawn(base + ["new-session", "-s", "burrow"], env)
    try:
        check("tmux drew", b"[burrow]" in read_until(fd, b"[burrow]", 10))
        os.write(fd, b"echo left $((6*7))\r")
        check("tmux left pane", b"left 42" in read_until(fd, b"left 42", 5))
        os.write(fd, b"\x02%")  # C-b %: split left and right
        read_for(fd, 0.5)
        os.write(fd, b"echo right $((7*8))\r")
        check("tmux right pane", b"right 56" in read_until(fd, b"right 56", 5))
        os.write(fd, b"\x02d")  # C-b d: detach
        check("tmux detached", b"detached" in read_until(fd, b"detached", 5))
        status = reap(pid, fd, 5)
        check("tmux client exited", status == 0)
        ls = subprocess.run(base + ["ls"], env=env, capture_output=True, text=True, timeout=10)
        check("tmux ls", ls.returncode == 0 and ls.stdout.startswith("burrow: 1 windows"))
        pid, fd = spawn(base + ["attach", "-t", "burrow"], env)
        again = read_until(fd, b"right 56", 10)
        check("tmux attached again", b"right 56" in again)
        os.write(fd, b"\x02o")  # C-b o: the other pane
        read_for(fd, 0.3)
        os.write(fd, b"tmux -S " + sock.encode() + b" kill-server\r")
        check("tmux killed", reap(pid, fd, 10) is not None)
    finally:
        subprocess.run(base + ["kill-server"], env=env, capture_output=True, timeout=10)
        try:
            os.kill(pid, signal.SIGKILL)
            os.waitpid(pid, 0)
        except (ProcessLookupError, ChildProcessError):
            pass

def run_fzf(fzf, work, shell):
    out = os.path.join(work, "picked.txt")
    env = {"TERM": "linux", "HOME": work, "PATH": "/usr/bin:/bin", "LANG": "C.UTF-8"}
    cmd = "printf 'alpha\\nbeta\\nburrow\\n' | " + fzf + " > " + out
    pid, fd = spawn([shell, "-c", cmd], env)
    try:
        check("fzf drew", b"3/3" in read_until(fd, b"3/3", 10))
        os.write(fd, b"bur")
        check("fzf filtered", b"1/3" in read_until(fd, b"1/3", 5))
        os.write(fd, b"\r")
        check("fzf exited", reap(pid, fd, 10) == 0)
        with open(out) as f:
            check("fzf picked", f.read() == "burrow\n")
    finally:
        try:
            os.kill(pid, signal.SIGKILL)
            os.waitpid(pid, 0)
        except (ProcessLookupError, ChildProcessError):
            pass

def run_less(less, work):
    path = os.path.join(work, "pages.txt")
    with open(path, "w") as f:
        f.write("".join("line %d\n" % i for i in range(1, 61)))
    env = {"TERM": "linux", "HOME": work, "PATH": "/usr/bin:/bin", "LANG": "C.UTF-8"}
    pid, fd = spawn([less, path], env)
    try:
        check("less drew", b"line 20" in read_until(fd, b"line 20", 10))
        os.write(fd, b" ")  # a page down
        check("less paged", b"line 40" in read_until(fd, b"line 40", 5))
        os.write(fd, b"q")
        check("less quit", reap(pid, fd, 10) == 0)
    finally:
        try:
            os.kill(pid, signal.SIGKILL)
            os.waitpid(pid, 0)
        except (ProcessLookupError, ChildProcessError):
            pass

def main():
    bindir, work = sys.argv[1], sys.argv[2]
    shell = sys.argv[3] if len(sys.argv) > 3 else "/bin/sh"
    run_tmux(os.path.join(bindir, "tmux"), work, shell)
    run_fzf(os.path.join(bindir, "fzf"), work, shell)
    run_less(os.path.join(bindir, "less"), work)
    print("tx: pty done", flush=True)

if __name__ == "__main__":
    main()
