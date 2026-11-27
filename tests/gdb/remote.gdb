# remote.gdb - the host's own gdb debugging crash on Burrow through
# gdbserver (W35-S06, make gdb-smoke; tests/smoke/gdb-remote.py gives the
# target remote first): a breakpoint, bt, a value, the SIGSEGV, kill.
# Docs: docs/04-plan/waves/WAVE-35-debugging.md.
set pagination off
set confirm off
set width 0
break inner
continue
bt
print depth
continue
info registers rip
kill
