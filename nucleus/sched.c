/* sched.c - switching, blocking, waking and the tick, on every CPU from one
 * run queue (W20-S06, ADR-0011). g_sched_lock is taken with IF=0 and held
 * across switch_to: the thread switched to releases it (its own caller of
 * schedule_locked, or thread_bootstrap / sched_start_tail when it is new),
 * so no CPU can pick a thread whose registers another CPU is still saving.
 * Lock order: an object's lock (futex bucket, irq, uthread FIFO) first,
 * then g_sched_lock; never another lock while holding it. Thread creation
 * and lookup live in thread.c.
 *
 * Which thread runs next is sched_pick.c's (BUG-0059: virtual run time,
 * woken kernel threads first at the next tick; nobody starves). BUG-0203:
 * a woken kernel thread with no CPU idle interrupts a busy one at once
 * (VEC_RESCHED) rather than waiting for a tick. */
#include "sched_priv.h"
#include "fpu.h"
#include "percpu.h"
#include "gdt.h"
#include "time.h"
#include "apic.h"
#include "smp.h"
#include "cpu.h"
#include "panic.h"
#include "syscall.h"
#include "tlb.h"
#include "cputime.h"
#include "debugregs.h"
#include "smt.h"
#include "trap.h"

#define MSR_FS_BASE 0xC0000100u
/* An idle CPU polls this long for a kick before it halts (W20-S08): waking a
 * halted CPU by IPI costs tens of microseconds under QEMU, and a request
 * and its answer often cross CPUs (a user thread, Go's dispatcher). */
#define IDLE_POLL_NS 200000ull

extern void switch_to(struct thread *prev, struct thread *next);   /* switch.asm */

struct spinlock g_sched_lock = SPINLOCK_INIT("sched");
uint64_t g_slot_busy[SLOT_WORDS], g_slot_runnable[SLOT_WORDS], g_slot_timed[SLOT_WORDS];   /* BUG-0156 */
static uint64_t g_switches;

struct thread *thread_current(void) { return (struct thread *)(uintptr_t)read_gs_qword(16); }   /* one load: percpu.current */
uint32_t thread_id(const struct thread *t) { return t->id; }
uint64_t sched_switch_count(void) { return __atomic_load_n(&g_switches, __ATOMIC_RELAXED); }

/* IF=0, g_sched_lock held; returns (in prev, maybe on another CPU) with it
 * held again. PIT-22's list, all of it per CPU. */
static void schedule_locked(void) {
    struct percpu *c = this_cpu();
    uint64_t now = time_monotonic_ns();
    struct thread *prev = c->current, *next = c->give_up ? c->idle : sched_pick(c, prev, now);
    c->give_up = 0;                     /* BUG-0127: smt_balance hands prev to another core */
    c->slice = 0;
    if (!prev->is_idle) sched_left(prev, now);   /* its virtual run time (sched_pick.c) */
    if (next == prev) {                 /* also: woken again before it could switch out */
        if (prev->state != T_RUNNING) sched_picked(prev, now);
        thread_set_state(prev, T_RUNNING);
        return;
    }
    sched_picked(next, now);
    if (prev->state == T_RUNNING && !prev->is_idle) sched_preempted(prev, now);
    else if (prev->state == T_RUNNING) thread_set_state(prev, T_RUNNABLE);
    thread_set_state(next, T_RUNNING);
    next->cpu = c->index;
    c->current = next;
    c->kstack_top = next->kstack_top;
    c->kstack_bottom = next->kstack_bottom;
    tss_set_rsp0(next->kstack_top);
    if (next->fs_base != prev->fs_base) wrmsr(MSR_FS_BASE, next->fs_base);
    if (next->gs_base != prev->gs_base) wrmsr(MSR_KERNEL_GS_BASE, next->gs_base);   /* ring 3's, after swapgs (BUG-0245) */
    if (next->cr3 != prev->cr3) {
        write_cr3(next->cr3);           /* flushes the TLB's user half */
        tlb_set_loaded(next->cr3);      /* after the flush: shootdowns now include this CPU */
    }
    if ((next->uspace != 0) != c->lstar_user) syscall_set_entry(next->uspace != 0);   /* ADR-0011 */
    debugregs_switch(c, next);         /* W35-S06: only when either has breakpoints */
    fpu_save(prev->fx);
    fpu_restore(next->fx);
    cputime_switch(prev, next, now);   /* W23-S02 */
    g_switches++;
    switch_to(prev, next);              /* returns when prev is picked again, on any CPU */
}

/* A new thread's first instructions run here with the lock still held. */
void sched_start_tail(void) { spin_unlock(&g_sched_lock); }

/* Lock held: tells one idle CPU that may run t (not this one: its own idle
 * loop or tick finds t), and one not told already, so a burst of wake-ups
 * spreads. A polling CPU sees the flag; a halted one also gets the IPI. The
 * flag is set before halted is read, as the idle loop sets halted before
 * reading the flag (both sequentially consistent): one of them sees the other. */
static void kick_cpu(struct percpu *c) {
    __atomic_store_n(&c->kicked, 1, __ATOMIC_SEQ_CST);
    if (__atomic_load_n(&c->halted, __ATOMIC_SEQ_CST)) lapic_send_ipi((uint8_t)c->apic_id, VEC_WAKE);
}

/* BUG-0127, lock held: every CPU's core, and whether it is busy (running a
 * thread, kicked to run one, or not scheduling yet). */
static uint32_t smt_fill(uint32_t core[SMP_MAX_CPUS], uint8_t busy[SMP_MAX_CPUS]) {
    uint32_t n = smp_cpu_count();
    for (uint32_t i = 0; i < n; i++) {
        const struct percpu *c = &g_cpus[i];
        core[i] = c->core;
        busy[i] = !c->idle || c->current != c->idle || c->kicked;
    }
    return n;
}

/* BUG-0203: VEC_RESCHED (IRQ context, IF=0): switch to a waiting woken
 * thread, or to a thread far enough behind in run time, now, as the next
 * tick would, unless this CPU's thread has a wake-up boost of its own. */
static void on_resched(struct trap_frame *f) {
    (void)f;
    struct percpu *c = this_cpu();
    lapic_eoi();
    __atomic_store_n(&c->resched, 0, __ATOMIC_RELEASE);
    if (!c->idle) return;
    spin_lock(&g_sched_lock);
    uint64_t now = time_monotonic_ns();
    if (c->current != c->idle && !c->current->boost_ticks &&
        (sched_woken_waits(c, now) || sched_tick_would_switch(c, now)))
        schedule_locked();
    spin_unlock(&g_sched_lock);
}

void sched_resched_init(void) { trap_set_handler(VEC_RESCHED, on_resched); }

/* Of the idle CPUs that may run t, one on an idle core first (BUG-0127). */
void sched_kick(const struct thread *t) {
    struct percpu *me = this_cpu();
    if (me->idle && me->current == me->idle && sched_can_run_on(t, me->index) &&
        !__atomic_exchange_n(&me->kicked, 1, __ATOMIC_SEQ_CST)) {
        /* W47-S03: an interrupt on an idle CPU woke t; its idle loop looks
         * again at once (polling or halted after the interrupt), so t runs
         * here with no IPI rather than at the next tick. Only the first:
         * when CPU 0's tick wakes several sleepers, the others go to other
         * idle CPUs as before (kicked counts this CPU as busy). */
        return;
    }
    uint32_t self = me->index, core[SMP_MAX_CPUS];
    uint8_t busy[SMP_MAX_CPUS], cand[SMP_MAX_CPUS];
    uint32_t n = smt_fill(core, busy);
    for (uint32_t i = 0; i < n; i++)
        cand[i] = i != self && !busy[i] && sched_can_run_on(t, i);
    busy[self] = 1;                     /* it may run t itself */
    struct smt_view v = { n, core, busy };
    int i = smt_pick_idle(&v, cand);
    if (i >= 0) kick_cpu(&g_cpus[i]);
    else sched_preempt_for(t, self);   /* BUG-0203: no CPU idles (resched.c) */
}

/* BUG-0127, lock held, on a busy CPU's tick: when its core's other
 * hyperthread is busy too and a whole core idles, its thread goes there.
 * This CPU switches to its idle thread and leaves the thread alone for
 * LEAVE_NS (sched_pick.c), so the kicked CPU picks it up. */
static void smt_balance(struct percpu *c, uint64_t now) {
    struct thread *t = c->current;
    if (t == c->idle || t->pin_cpu != PIN_ANY) return;
    uint32_t core[SMP_MAX_CPUS];
    uint8_t busy[SMP_MAX_CPUS];
    struct smt_view v = { smt_fill(core, busy), core, busy };
    int j = smt_move_target(&v, c->index);
    if (j < 0) return;
    t->left_cpu = c->index + 1;
    t->left_ns = now;
    kick_cpu(&g_cpus[j]);
    c->give_up = 1;
    schedule_locked();
}

/* Idle and nothing to run: poll for a kick (or mailbox work) a little, then
 * halt until an interrupt. IF=1 on entry and exit. */
static void idle_wait(struct percpu *c) {
    uint64_t until = time_monotonic_ns() + IDLE_POLL_NS;
    while (time_monotonic_ns() < until)
        if (__atomic_load_n(&c->kicked, __ATOMIC_ACQUIRE) || c->fn) return;
        else cpu_pause();
    cpu_cli();
    __atomic_store_n(&c->halted, 1, __ATOMIC_SEQ_CST);
    if (!__atomic_load_n(&c->kicked, __ATOMIC_SEQ_CST) && !c->fn) cpu_sti_hlt();   /* an IPI after sti ends the hlt */
    __atomic_store_n(&c->halted, 0, __ATOMIC_RELAXED);
    cpu_sti();
}

/* Only the threads waiting with a timeout (g_slot_timed, BUG-0156). */
static void wake_sleepers(void) {
    uint64_t now = time_monotonic_ns();
    for (int32_t i = slotbits_next(g_slot_timed, SLOT_WORDS, -1); i >= 0; i = slotbits_next(g_slot_timed, SLOT_WORDS, i)) {
        struct thread *t = &g_threads[i];
        if ((t->state == T_SLEEPING || t->state == T_BLOCKED) && t->wake_ns && now >= t->wake_ns) {
            if (t->state == T_BLOCKED) t->timed_out = 1;
            thread_set_wake(t, 0);
            sched_make_woken(t);
            sched_kick(t);
        }
    }
}

/* Every CPU's timer tick (IRQ context, IF=0). CPU 0 wakes the sleepers. A
 * slice ends after TIMESLICE_TICKS, or now if sched_pick.c's rules say so. */
void sched_on_tick(void) {
    struct percpu *c = this_cpu();
    if (!c->idle) return;               /* this CPU does not schedule yet */
    spin_lock(&g_sched_lock);
    cputime_tick(c->current, time_monotonic_ns());   /* a reader is never more than a tick behind */
    if (c->index == 0) wake_sleepers();
    if (++c->slice >= TIMESLICE_TICKS || c->current == c->idle || sched_tick_preempts(c, time_monotonic_ns()))
        schedule_locked();
    else
        smt_balance(c, time_monotonic_ns());   /* BUG-0127 */
    spin_unlock(&g_sched_lock);
}

/* Every CPU's idle thread: run the mailbox (smp.c), any runnable thread,
 * else poll for a kick and then hlt (idle_wait). */
void sched_idle(void) {
    struct percpu *c = this_cpu();     /* the idle thread never leaves its CPU */
    for (;;) {
        cpu_cli();
        smp_mailbox_run();
        spin_lock(&g_sched_lock);
        c->kicked = 0;                  /* this look covers every kick so far */
        uint64_t before = g_switches;
        schedule_locked();
        int ran = g_switches != before;
        spin_unlock(&g_sched_lock);
        cpu_sti();
        if (!ran) idle_wait(c);         /* else there may be more: look again */
    }
}

void thread_yield(void) {
    uint64_t f = irq_save();
    spin_lock(&g_sched_lock);
    schedule_locked();
    spin_unlock(&g_sched_lock);
    irq_restore(f);
}

static void mark_blocked(uint64_t timeout_ns) {
    struct thread *t = this_cpu()->current;
    t->timed_out = 0;
    thread_set_wake(t, timeout_ns ? time_monotonic_ns() + timeout_ns : 0);
    thread_set_state(t, T_BLOCKED);
}

void thread_block(uint64_t timeout_ns) {
    spin_lock(&g_sched_lock);
    mark_blocked(timeout_ns);
    schedule_locked();
    spin_unlock(&g_sched_lock);
}

/* Blocked under g_sched_lock before `lock` drops: a waker on any CPU takes
 * `lock`, then g_sched_lock, and finds us blocked (PIT-23). */
void thread_block_unlock(uint64_t timeout_ns, struct spinlock *lock) {
    spin_lock(&g_sched_lock);
    mark_blocked(timeout_ns);
    spin_unlock(lock);
    schedule_locked();
    spin_unlock(&g_sched_lock);
}

void thread_wake(struct thread *t) {
    uint64_t f = spin_lock_irqsave(&g_sched_lock);
    if (t->state == T_BLOCKED) {
        thread_set_wake(t, 0);
        sched_make_woken(t);
        sched_kick(t);
    }
    spin_unlock_irqrestore(&g_sched_lock, f);
}

void thread_poke(struct thread *t) {
    uint64_t f = spin_lock_irqsave(&g_sched_lock);
    if (t->state == T_RUNNING && t->cpu != this_cpu()->index)
        lapic_send_ipi((uint8_t)g_cpus[t->cpu].apic_id, VEC_WAKE);
    spin_unlock_irqrestore(&g_sched_lock, f);
}

void thread_sleep_ns(uint64_t ns) {
    uint64_t f = irq_save();
    spin_lock(&g_sched_lock);
    struct thread *t = this_cpu()->current;
    thread_set_wake(t, time_monotonic_ns() + (ns ? ns : 1));
    thread_set_state(t, T_SLEEPING);
    schedule_locked();
    spin_unlock(&g_sched_lock);
    irq_restore(f);
}

void thread_exit(void) {
    cpu_cli();
    spin_lock(&g_sched_lock);
    thread_set_state(this_cpu()->current, T_DEAD);   /* thread_join frees the slot under the lock */
    schedule_locked();
    panic("dead thread was scheduled");
}
