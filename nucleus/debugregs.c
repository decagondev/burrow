/* debugregs.c - W35-S06: hardware breakpoints and watchpoints for user
 * threads (NUCLEUS_ABI 0x1032, nu_uthread_debugregs). Each thread keeps
 * DR0-DR3 and DR7 (struct thread's dr); a switch, and every return to
 * ring 3 (W35-S07: a thread Go answered before it blocked never switched),
 * loads them only when the thread has one armed or the CPU still holds
 * another thread's, so threads without breakpoints cost nothing. A #DB passes its DR6 to Go
 * (trap.c), which tells a watchpoint from a single step. Mechanism only:
 * Linux's rules for what gdb may set are kernel/proc/ptracedr.go's; this
 * must never load a value dr_clean refused, so no breakpoint watches kernel
 * memory or I/O ports. Docs: docs/02-architecture/NUCLEUS_ABI.md. */
#include "debugregs.h"
#include "uthread.h"
#include "uspace.h"
#include "sched.h"
#include "percpu.h"
#include "cpu.h"
#include "errno.h"
#include "lib_string.h"

long uthread_debugregs(uint64_t tid, uint64_t *buf, int write) {
    uint64_t fl;
    struct thread *t = uthread_held(tid, &fl);
    long rc = 0;
    if (!t) {
        rc = -EBUSY;
    } else if (write) {
        uint64_t clean[DR_COUNT];
        rc = dr_clean(buf, clean, USER_VA_TOP);
        if (rc == 0) memcpy(t->dr, clean, sizeof clean);
    } else {
        memcpy(buf, t->dr, sizeof t->dr);
    }
    uthread_unlock(fl);
    return rc;
}

void debugregs_switch(struct percpu *c, const struct thread *next) {
    uint64_t want = next->dr[DR7_INDEX];
    if (!want && !c->dr7) return;
    if (want) write_dr_addrs(next->dr);
    write_dr7(want);
    c->dr7 = want;
}

uint64_t debugregs_take_dr6(void) {
    uint64_t v = read_dr6();
    write_dr6(DR6_RESET);
    return v;
}
