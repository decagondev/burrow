#!/usr/bin/env python3
# pty.py - W34-S03: Neovim's terminal interface on a pseudo-terminal, the
# way a login or st runs it: nvim on a pty with TERM=linux (the console's
# terminal type from S04), 24x80, a line typed in insert mode and written, the
# window resized (TIOCSWINSZ, SIGWINCH to nvim), Ctrl-Z and fg skipped (no
# shell), then :q. Prints "nv: pty ..." lines and checks the file nvim wrote.
# It must never leave nvim running: the child is killed on any failure.
# Docs: docs/04-plan/waves/WAVE-34-dev-tools.md (S03, S04).
#
# Usage: pty.py <nvim> <work-dir>
import fcntl, os, select, signal, struct, sys, termios, time

def read_for(fd, seconds):
    """Read what nvim draws until it has been quiet for `seconds`."""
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

def winsize(fd, rows, cols):
    fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", rows, cols, 0, 0))

def main():
    nvim, work = sys.argv[1], sys.argv[2]
    path = os.path.join(work, "pty.txt")
    pid, fd = os.forkpty()
    if pid == 0:
        os.environ["TERM"] = "linux"
        os.execv(nvim, [nvim, "--clean", "-n", path])
    try:
        winsize(fd, 24, 80)
        # nvim asks the terminal for its background colour and waits up to
        # about a second for an answer (none comes: E1568) before it draws
        screen, deadline = b"", time.time() + 10
        while b"pty.txt" not in screen and time.time() < deadline:
            screen += read_for(fd, 0.2)
        print("nv: pty drew", "ok" if b"pty.txt" in screen else "FAIL")
        os.write(fd, b"ihello from a pty\x1b")
        read_for(fd, 0.3)
        winsize(fd, 30, 100)
        os.kill(pid, signal.SIGWINCH)  # Linux sends it too; once more is harmless
        read_for(fd, 0.5)
        os.write(fd, b":w\r")
        read_for(fd, 0.5)
        os.write(fd, b":q\r")
        deadline = time.time() + 10
        status = None
        while time.time() < deadline:
            read_for(fd, 0.1)
            done, status = os.waitpid(pid, os.WNOHANG)
            if done:
                break
        else:
            raise SystemExit("nv: pty FAIL nvim did not quit")
        print("nv: pty exit", os.waitstatus_to_exitcode(status))
        with open(path) as f:
            text = f.read()
        print("nv: pty write", "ok" if text == "hello from a pty\n" else "FAIL %r" % text)
        print("nv: pty done")
    except BaseException:
        os.kill(pid, signal.SIGKILL)
        raise

main()
