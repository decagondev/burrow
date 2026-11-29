/* cgcalls.c - the cpu cgroups' nucleus calls (W39-S05, NUCLEUS_ABI
 * 0x1033-0x1036): nu_cgroup_set makes or changes a group (weight 1..10000,
 * a quota per period in ns, -1 for none), nu_cgroup_move puts a user thread
 * in one (0: none), nu_cgroup_destroy takes a group away (its threads in
 * none), nu_cgroup_stat copies cpu.stat's four counts. Every one holds
 * g_sched_lock with interrupts off; a kernel thread (Go's or the nucleus's)
 * is never put in a group, so it is never throttled (PIT-163).
 * Docs: docs/02-architecture/NUCLEUS_ABI.md, docs/04-plan/waves/WAVE-39-jails.md. */
#include "cgcalls.h"
#include "cgsched.h"
#include "sched_priv.h"
#include "time.h"
#include "errno.h"
#include "cpu.h"

long cgroup_set(uint32_t id, uint32_t weight, int64_t quota_ns, uint64_t period_ns) {
    uint64_t fl = irq_save();
    spin_lock(&g_sched_lock);
    int r = cgs_set(&g_cgsched, id, weight, quota_ns, period_ns, time_monotonic_ns());
    spin_unlock(&g_sched_lock);
    irq_restore(fl);
    return r;
}

long cgroup_move(uint32_t tid, uint32_t id) {
    struct thread *t = thread_find(tid);   /* it takes g_sched_lock itself */
    uint64_t fl = irq_save();
    spin_lock(&g_sched_lock);
    long r = 0;
    if (!t || t->id != tid || !t->uspace) r = -ESRCH;   /* gone, or its slot reused, since */
    else if (id != 0 && !cgs_valid(&g_cgsched, id)) r = -EINVAL;
    else t->cg = id;
    spin_unlock(&g_sched_lock);
    irq_restore(fl);
    return r;
}

long cgroup_destroy(uint32_t id) {
    if (id == 0 || id >= CGS_MAX) return -EINVAL;
    uint64_t fl = irq_save();
    spin_lock(&g_sched_lock);
    for (uint32_t k = 0; k < THREADS_MAX; k++)
        if (g_threads[k].cg == id) g_threads[k].cg = 0;
    cgs_destroy(&g_cgsched, id);
    spin_unlock(&g_sched_lock);
    irq_restore(fl);
    return 0;
}

long cgroup_stat(uint32_t id, uint64_t *out) {
    struct cgs_stat s;
    uint64_t fl = irq_save();
    spin_lock(&g_sched_lock);
    cgs_stat(&g_cgsched, id, &s);
    spin_unlock(&g_sched_lock);
    irq_restore(fl);
    out[0] = s.usage_ns;
    out[1] = s.periods;
    out[2] = s.throttled_periods;
    out[3] = s.throttled_ns;
    return 0;
}
