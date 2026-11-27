# threads.gdb - gdb -batch -x threads.gdb threads (W35-S05): break, run,
# step, finish, next, print, a watchpoint, info threads and a thread switch,
# info registers with an AVX register. Its output is compared with the
# host's in W35-S06 (addresses and thread ids masked). Docs:
# docs/04-plan/waves/WAVE-35-debugging.md.
set pagination off
set confirm off
set width 0
break add
run
bt
step
print sum
finish
next
print r
watch watched
continue
continue
delete
info threads
thread 2
bt 1
thread 1
break ymm_done
continue
info registers ymm0
print $ymm0.v8_float
delete
continue
