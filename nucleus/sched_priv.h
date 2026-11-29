/* sched_priv.h - what sched.c (switching, blocking, the tick) and thread.c
 * (creating, joining, finding threads) share. Never included outside those
 * two files. W20-S06, ADR-0011: one run queue under g_sched_lock. */
#ifndef NUCLEUS_SCHED_PRIV_H
#define NUCLEUS_SCHED_PRIV_H
#include "sched.h"
#include "spinlock.h"

/* Kernel stacks: slot i at KSTACK_REGION + i * KSTACK_SLOT; the first page of
 * each slot stays unmapped (guard). Upper half: shared by every address space. */
#define KSTACK_REGION 0xFFFFFFFFC0000000ull
#define KSTACK_SLOT   (KSTACK_BYTES + PAGE_4K)
#define PIN_ANY       (-1)

extern struct thread g_threads[THREADS_MAX];
/* Every thread's state, g_next_id, and each CPU's current/idle choice. Taken
 * with IF=0; held across switch_to and released by the thread switched to. */
extern struct spinlock g_sched_lock;
extern uint32_t g_next_id;

void sched_kick(const struct thread *t);   /* g_sched_lock held: wake an idle CPU for t */

static inline int sched_can_run_on(const struct thread *t, uint32_t cpu) {
    return !t->is_idle && (t->pin_cpu == PIN_ANY || (uint32_t)t->pin_cpu == cpu);
}

/* The picking policy (sched_pick.c, BUG-0059), all with g_sched_lock held. */
struct percpu;
void sched_new(struct thread *t);          /* a new thread: runnable */
void sched_make_woken(struct thread *t);   /* runnable through a wake-up: a kernel thread goes first */
struct thread *sched_pick(struct percpu *c, struct thread *from, uint64_t now_ns);
void sched_picked(struct thread *t, uint64_t now_ns);   /* t runs now: a woken one keeps a slice of priority */
void sched_left(struct thread *t, uint64_t now_ns);     /* charge t's stint so far to its virtual run time */
void sched_preempted(struct thread *t, uint64_t now_ns);   /* running -> runnable */
int sched_tick_preempts(struct percpu *c, uint64_t now_ns); /* a tick: should c switch now? */
void sched_on_tick(void);                  /* time.c's hook on every CPU */
void sched_start_tail(void);               /* a new thread drops the lock it was switched to with */
struct cgs_table;
extern struct cgs_table g_cgsched;         /* W39-S05: the cpu cgroups (cgsched.h, cgcalls.c) */
#endif
