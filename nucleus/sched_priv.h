/* sched_priv.h - what sched.c (switching, blocking, the tick) and thread.c
 * (creating, joining, finding threads) share. Never included outside those
 * two files. W20-S06, ADR-0011: one run queue under g_sched_lock. */
#ifndef NUCLEUS_SCHED_PRIV_H
#define NUCLEUS_SCHED_PRIV_H
#include "sched.h"
#include "spinlock.h"
#include "slotbits.h"

/* Kernel stacks: slot i at KSTACK_REGION + i * KSTACK_SLOT; the first page of
 * each slot stays unmapped (guard). Upper half: shared by every address space. */
#define KSTACK_REGION 0xFFFFFFFFC0000000ull
#define KSTACK_SLOT   (KSTACK_BYTES + PAGE_4K)
#define PIN_ANY       (-1)

/* The thread table lives at THREAD_TABLE_VA (linker.ld names g_threads
 * there), mapped from frames by thread_table_map before sched_init uses it:
 * at 4096 slots it no longer fits the nucleus's window (BUG-0156). */
#define THREAD_TABLE_VA 0xFFFFFFFFD0000000ull
extern struct thread g_threads[THREADS_MAX];
_Static_assert(THREADS_MAX == 1u << THREAD_SLOT_BITS, "a thread id's slot bits");
/* Every thread's state, and each CPU's current/idle choice. Taken with IF=0;
 * held across switch_to and released by the thread switched to. */
extern struct spinlock g_sched_lock;

/* BUG-0156: which slots are taken, runnable, or waiting with a timeout, kept
 * with every change of state or wake_ns (both only through these, under
 * g_sched_lock), so the scheduler visits those threads and not every slot. */
#define SLOT_WORDS (THREADS_MAX / 64u)
extern uint64_t g_slot_busy[SLOT_WORDS], g_slot_runnable[SLOT_WORDS], g_slot_timed[SLOT_WORDS];

static inline uint32_t thread_slot(const struct thread *t) { return (uint32_t)(t - g_threads); }

static inline void thread_set_state(struct thread *t, enum thread_state s) {
    uint32_t i = thread_slot(t);
    t->state = s;
    slotbits_put(g_slot_busy, i, s != T_FREE);
    slotbits_put(g_slot_runnable, i, s == T_RUNNABLE);
}

static inline void thread_set_wake(struct thread *t, uint64_t ns) {
    t->wake_ns = ns;
    slotbits_put(g_slot_timed, thread_slot(t), ns != 0);
}

/* The next runnable slot after `after` (-1: the first), or -1. */
static inline int32_t runnable_after(int32_t after) { return slotbits_next(g_slot_runnable, SLOT_WORDS, after); }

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
int sched_woken_waits(const struct percpu *c, uint64_t now_ns); /* BUG-0203: a woken thread c may run waits */
int sched_tick_would_take(const struct percpu *c, const struct thread *t, uint64_t now_ns); /* BUG-0203 */
int sched_tick_would_switch(const struct percpu *c, uint64_t now_ns); /* BUG-0203 */
void sched_on_tick(void);                  /* time.c's hook on every CPU */
void sched_resched_init(void);             /* BUG-0203: VEC_RESCHED's handler */
void sched_preempt_for(const struct thread *t, uint32_t self); /* BUG-0203, resched.c */
void sched_start_tail(void);               /* a new thread drops the lock it was switched to with */
struct cgs_table;
extern struct cgs_table g_cgsched;         /* W39-S05: the cpu cgroups (cgsched.h, cgcalls.c) */
#endif
