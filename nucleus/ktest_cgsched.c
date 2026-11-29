/* ktest_cgsched.c - W39-S05, suite "cgsched", on -smp 1 and 4: two
 * spinners pinned to one CPU in groups of weight 100 and 300 share it about
 * 1:3; a quota of 25 ms in 100 ms holds a spinner to about a quarter of a
 * CPU, and lifting the quota gives it back the rest; nu_cgroup_move refuses
 * a kernel thread (PIT-163: only user threads join groups; the test puts
 * its spinners in groups directly, as cgcalls.c would a user thread) and
 * destroying a group takes its threads out of it. Shares are counted in
 * loop turns and CPU time over 400 ms, with room for TCG's noise.
 * Docs: docs/04-plan/waves/WAVE-39-jails.md (S05). */
#include "ktest.h"
#include "sched.h"
#include "sched_priv.h"
#include "smp.h"
#include "time.h"
#include "cpu.h"
#include "cputime.h"
#include "cgsched.h"
#include "cgcalls.h"
#include "errno.h"
#include "kprintf.h"

#define RUN_NS    400000000ull   /* 400 ms */
#define PERIOD_NS 100000000ull   /* 100 ms */
#define QUOTA_NS  25000000ll     /* 25 ms */

static volatile uint32_t g_stop;
static volatile uint64_t g_turns[2];

static void spinner(void *arg) {
    uint32_t i = (uint32_t)(uintptr_t)arg;
    while (!g_stop) {
        g_turns[i]++;
        cpu_pause();
    }
}

/* in_group puts t in group id as nu_cgroup_move would a user thread. */
static void in_group(struct thread *t, uint32_t id) {
    uint64_t fl = irq_save();
    spin_lock(&g_sched_lock);
    t->cg = id;
    spin_unlock(&g_sched_lock);
    irq_restore(fl);
}

static uint32_t last_cpu(void) { return smp_cpu_count() - 1; }

int kt_cgsched_weights(void) {
    KT_CHECK(cgroup_set(1, 100, CGS_NO_QUOTA, PERIOD_NS) == 0);
    KT_CHECK(cgroup_set(2, 300, CGS_NO_QUOTA, PERIOD_NS) == 0);
    g_stop = 0;
    g_turns[0] = g_turns[1] = 0;
    struct thread *a = thread_create_on("cg-light", spinner, (void *)0, last_cpu());
    struct thread *b = thread_create_on("cg-heavy", spinner, (void *)1, last_cpu());
    KT_CHECK(a && b);
    in_group(a, 1);
    in_group(b, 2);
    thread_sleep_ns(RUN_NS);
    uint64_t light = g_turns[0], heavy = g_turns[1];
    g_stop = 1;
    thread_join(a);
    thread_join(b);
    kprintf("[ktest] cgsched weights: %u : %u turns\n", (unsigned)(light >> 10), (unsigned)(heavy >> 10));
    KT_CHECK(light > 0 && heavy >= 2 * light && heavy <= 4 * light);   /* 3, within TCG's noise */
    cgroup_destroy(1);
    cgroup_destroy(2);
    return 0;
}

/* busy is t's CPU time in ns. */
static uint64_t busy(struct thread *t) {
    uint64_t u = 0, s = 0, fl = irq_save();
    cputime_thread(t, &u, &s);
    irq_restore(fl);
    return u + s;
}

int kt_cgsched_quota(void) {
    KT_CHECK(cgroup_set(3, 100, QUOTA_NS, PERIOD_NS) == 0);
    g_stop = 0;
    struct thread *a = thread_create_on("cg-quota", spinner, (void *)0, last_cpu());
    KT_CHECK(a != 0);
    in_group(a, 3);
    uint64_t t0 = busy(a), w0 = time_monotonic_ns();
    thread_sleep_ns(RUN_NS);
    uint64_t used = busy(a) - t0, wall = time_monotonic_ns() - w0;
    uint64_t st[4];
    cgroup_stat(3, st);
    kprintf("[ktest] cgsched quota: %u%% of a CPU, %u periods throttled\n", (unsigned)(used * 100 / wall), (unsigned)st[2]);
    KT_CHECK(used * 100 / wall >= 15 && used * 100 / wall <= 35);   /* 25%: a quarter, ticks' grain */
    KT_CHECK(st[2] >= 2 && st[3] > 0);
    KT_CHECK(cgroup_set(3, 100, CGS_NO_QUOTA, PERIOD_NS) == 0);     /* the quota lifted */
    t0 = busy(a);
    w0 = time_monotonic_ns();
    thread_sleep_ns(RUN_NS / 2);
    used = busy(a) - t0;
    wall = time_monotonic_ns() - w0;
    g_stop = 1;
    thread_join(a);
    KT_CHECK(used * 100 / wall >= 60);   /* most of its CPU again (the main thread wakes on it too on -smp 1) */
    cgroup_destroy(3);
    return 0;
}

int kt_cgsched_calls(void) {
    KT_CHECK(cgroup_set(4, 0, CGS_NO_QUOTA, PERIOD_NS) == -EINVAL);
    KT_CHECK(cgroup_set(CGS_MAX, 100, CGS_NO_QUOTA, PERIOD_NS) == -EINVAL);
    KT_CHECK(cgroup_set(4, 100, CGS_NO_QUOTA, PERIOD_NS) == 0);
    KT_CHECK(cgroup_move(thread_id(thread_current()), 4) == -ESRCH);   /* a kernel thread: never in a group */
    g_stop = 0;
    struct thread *a = thread_create_on("cg-moved", spinner, (void *)0, last_cpu());
    KT_CHECK(a != 0);
    in_group(a, 4);
    KT_CHECK(cgroup_destroy(4) == 0);
    KT_CHECK(a->cg == 0);   /* out of the group it was in */
    g_stop = 1;
    thread_join(a);
    return 0;
}
