# tui.gdb - gdb -tui -x tui.gdb crash in st on Burrow (W35-S06, make
# gdb-smoke): stops at inner, so the TUI's source window shows crash.c with
# the stopped line marked; the keys file takes a screendump and types quit.
# Docs: docs/04-plan/waves/WAVE-35-debugging.md.
set pagination off
set confirm off
break inner
run
