/* resched.c - BUG-0203: which busy CPU a woken thread interrupts when
 * none idles. sched.c's sched_kick calls it under g_sched_lock with
 * IF=0; the interrupt's handler (on_resched) is sched.c's, since the
 * switch is. Never takes a lock; never interrupts a CPU whose thread has
 * a wake-up boost of its own, or the calling CPU.
 * Docs: docs/living/BUGS_AND_MITIGATIONS.md BUG-0203. */
#include "sched_priv.h"
#include "percpu.h"
#include "smp.h"
#include "apic.h"
#include "time.h"

/* BUG-0203, lock held: kernel thread t was woken and no CPU idles, so it
 * would wait for some CPU's tick (up to 1 ms on every system call while
 * user threads keep the CPUs busy: .NET's JIT). One other CPU that may run
 * t, running a thread with no wake-up boost of its own (a user thread, or
 * a kernel thread past its first slice), gets VEC_RESCHED and switches at
 * once; resched keeps it to one interrupt in flight per CPU. The CPUs are
 * tried round from where the last one was found. A woken user thread (an
 * answered system call) interrupts only a CPU whose next tick would switch
 * to it anyway: one running a thread more than GRAN_NS ahead in run time
 * (sched_pick.c), so threads waking each other cannot storm. */
static uint32_t g_resched_next;
void sched_preempt_for(const struct thread *t, uint32_t self) {
    uint32_t n = smp_cpu_count();
    uint64_t now = time_monotonic_ns();
    for (uint32_t k = 0; k < n; k++) {
        uint32_t i = (g_resched_next + k) % n;
        struct percpu *c = &g_cpus[i];
        if (i == self || !c->idle || c->current == c->idle || c->current->boost_ticks ||
            !sched_can_run_on(t, i) || __atomic_load_n(&c->resched, __ATOMIC_ACQUIRE)) continue;
        if (t->uspace && !sched_tick_would_take(c, t, now)) continue;
        __atomic_store_n(&c->resched, 1, __ATOMIC_RELEASE);
        lapic_send_ipi((uint8_t)c->apic_id, VEC_RESCHED);
        g_resched_next = i + 1;
        return;
    }
}
