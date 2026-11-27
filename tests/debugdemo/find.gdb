# find.gdb - gdb -batch -x find.gdb ./buggy (W35-S07, the M35 demo): run to
# the crash, where it died and with what pointer; then a hardware
# watchpoint on that pointer and a second run, which stops where main sets
# it and then in the thread that breaks it. The watchpoint is set before
# the run rather than at a breakpoint on main: stepping over a breakpoint
# whose instruction is the watched store never finishes under QEMU's TCG
# (BUG-0126). Docs: docs/04-plan/waves/WAVE-35-debugging.md.
set pagination off
set confirm off
set width 0
run
bt
print st.out
print &result
watch st.out
run
continue
bt
print i
print end
info threads
kill
