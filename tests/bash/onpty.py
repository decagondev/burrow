#!/usr/bin/env python3
# onpty.py - runs a command on a pseudo-terminal of its own (W46-S02), so
# the host's run of bash's tests has a controlling terminal nobody types
# into, as Burrow's run has the console: read2.sub reads /dev/tty with a
# timeout, and history4.sub's `bash -i` died with SIGFPE without one. Its
# output is passed through; its exit status is the command's. Never writes
# to the terminal it was started from but the command's output.
# Docs: docs/04-plan/waves/WAVE-46-bash-gnu.md (S02).
#
# Usage: onpty.py <command> [args...]
import os
import sys

# tests/bash/pty.py (the census's) sits beside this file: take Python's own
sys.path = [p for p in sys.path if os.path.abspath(p or ".") != os.path.dirname(os.path.abspath(__file__))]
import pty  # noqa: E402
import signal  # noqa: E402

# Python ignores SIGPIPE and SIGXFSZ, and an ignored signal outlives exec:
# the tests want a shell's defaults (comsub, histexpand, lastpipe)
for s in (signal.SIGPIPE, signal.SIGXFSZ):
    signal.signal(s, signal.SIG_DFL)
sys.exit(os.waitstatus_to_exitcode(pty.spawn(sys.argv[1:])))
