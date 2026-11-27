# attach.gdb - gdb -batch -p <pid of crash spin> -x attach.gdb (W35-S05):
# where the attached program is, a step out of its sleep, detach; the
# program then runs to its end. Docs: docs/04-plan/waves/WAVE-35-debugging.md.
set pagination off
set confirm off
set width 0
bt 1
finish
detach
