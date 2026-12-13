/* ktest_wakeipi.c - BUG-0203, suite "smp" (-smp 4): a kernel thread woken
 * while every CPU is busy runs within microseconds, not at the next timer
 * tick. Spinners pinned to CPUs 1..n-1 and main spinning on CPU 0 leave no
 * CPU idle; main wakes a blocked waiter (unpinned) TRIALS times and times
 * each wake-up until the waiter runs. Before the fix only a tick switched
 * to it (up to 1 ms, half on average); with it sched_kick interrupts a CPU
 * whose thread has no wake-up boost (VEC_RESCHED). The bound is far below
 * a tick but loose enough for TCG. Docs: BUGS_AND_MITIGATIONS.md BUG-0203. */
#include "ktest.h"
#include "sched.h"
#include "smp.h"
#include "percpu.h"
#include "time.h"
#include "cpu.h"
#include "kprintf.h"

#define TRIALS       40u
#define FAST_NS      250000ull      /* a quarter of a tick */
#define FAST_NEEDED  32u            /* of TRIALS: a tick's wait is fast by luck about a quarter of the time */
#define SETTLE_NS    20000000ull    /* 20 ms: every spinner on its CPU */
#define WAIT_LIMIT   100000000ull   /* 100 ms: a wake-up that never runs fails the test */

static volatile uint32_t g_stop;
static volatile uint64_t g_ran_ns;    /* when the waiter last ran after a wake-up */
static volatile uint32_t g_rounds;    /* wake-ups the waiter has seen */

static void spin(void *arg) {
    (void)arg;
    while (!g_stop) cpu_pause();
}

static void waiter(void *arg) {
    (void)arg;
    while (!g_stop) {
        thread_block(0);
        g_ran_ns = time_monotonic_ns();
        g_rounds++;
    }
}

/* Waits (spinning, so this CPU stays busy) until t is blocked; 0 on time. */
static int wait_blocked(struct thread *t) {
    uint64_t until = time_monotonic_ns() + WAIT_LIMIT;
    while (__atomic_load_n(&t->state, __ATOMIC_ACQUIRE) != T_BLOCKED)
        if (time_monotonic_ns() > until) return -1;
        else cpu_pause();
    return 0;
}

int kt_bug0203_wake_while_busy(void) {
    uint32_t n = smp_cpu_count();
    KT_CHECK(n >= 2);
    struct thread *sp[SMP_MAX_CPUS] = {0};
    g_stop = 0;
    g_rounds = 0;
    struct thread *w = thread_create("bug0203-waiter", waiter, 0);
    KT_CHECK(w != 0);
    KT_CHECK(wait_blocked(w) == 0);
    for (uint32_t i = 1; i < n; i++) KT_CHECK((sp[i] = thread_create_on("bug0203-spin", spin, 0, i)) != 0);
    uint64_t settle = time_monotonic_ns() + SETTLE_NS;
    while (time_monotonic_ns() < settle) cpu_pause();
    uint32_t fast = 0, worst_us = 0, ok = 1;
    for (uint32_t k = 0; k < TRIALS && ok; k++) {
        if (wait_blocked(w) != 0) { ok = 0; break; }
        uint32_t before = g_rounds;
        uint64_t t0 = time_monotonic_ns();
        thread_wake(w);
        while (g_rounds == before)
            if (time_monotonic_ns() - t0 > WAIT_LIMIT) { ok = 0; break; }
            else cpu_pause();
        if (!ok) break;
        uint64_t d = g_ran_ns - t0;
        if (d < FAST_NS) fast++;
        if (d / 1000 > worst_us) worst_us = (uint32_t)(d / 1000);
    }
    kprintf("[ktest] bug0203: %u of %u wake-ups ran within %u us (worst %u us)\n",
            fast, TRIALS, (uint32_t)(FAST_NS / 1000), worst_us);
    g_stop = 1;
    thread_wake(w);
    for (uint32_t i = 1; i < n; i++) thread_join(sp[i]);
    thread_join(w);
    KT_CHECK(ok);
    KT_CHECK(fast >= FAST_NEEDED);
    return 0;
}
