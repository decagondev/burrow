/* debugregs.h - W35-S06: user threads' debug registers (debugregs.c):
 * hardware breakpoints and watchpoints for ptrace, NUCLEUS_ABI 0x1032.
 * Docs: docs/02-architecture/NUCLEUS_ABI.md. */
#ifndef BURROW_NUCLEUS_DEBUGREGS_H
#define BURROW_NUCLEUS_DEBUGREGS_H
#include <stdint.h>
#include "drclean.h"

struct percpu;
struct thread;

/* A held thread's DR0-DR3 and DR7 (DR_COUNT values at buf): read, or write
 * through dr_clean. -EBUSY unless Go holds the thread, -EINVAL for what
 * dr_clean refuses. */
long uthread_debugregs(uint64_t tid, uint64_t *buf, int write);
/* At a switch to next on CPU c (g_sched_lock held), and again as next
 * returns to ring 3 (Go may have changed them while it held next, and an
 * answer that came before next blocked means no switch): load next's
 * registers when it has any armed or c holds someone else's. */
void debugregs_switch(struct percpu *c, const struct thread *next);
/* The #DB's DR6, which is then reset (a #DB leaves its bits set). */
uint64_t debugregs_take_dr6(void);

#endif
