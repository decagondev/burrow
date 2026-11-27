# crash.gdb - gdb -batch -x crash.gdb crash (W35-S05): run to the SIGSEGV,
# bt, print the arguments and the pointer, up a frame, info registers rip.
# Docs: docs/04-plan/waves/WAVE-35-debugging.md.
set pagination off
set confirm off
set width 0
run
bt
print depth
print target
up
print depth
info registers rip
kill
