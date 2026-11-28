/* ktest_smt.c - BUG-0127, suite "smt" on QEMU -smp 4,cores=2,threads=2:
 * the nucleus reads which CPUs share a core, and two busy threads left on
 * one core's two hyperthreads while the other core idles are spread over
 * both cores within a few ticks (sched.c's smt_balance). Never run on a
 * machine without hyperthreads: the suite's Makefile line gives QEMU the
 * topology. Docs: docs/living/BUGS_AND_MITIGATIONS.md BUG-0127. */
#include "ktest.h"
#include "sched.h"
#include "smp.h"
#include "percpu.h"
#include "time.h"
#include "cpu.h"

#define SPINNERS       4u
#define SETTLE_NS      50000000ull    /* 50 ms: every spinner placed and running */
#define SPREAD_WAIT_NS 200000000ull   /* 200 ms: far more than the few ticks a move takes */

static volatile uint32_t g_stop[SPINNERS];
static volatile uint32_t g_where[SPINNERS];   /* the CPU index a spinner last ran on */

static void spinner(void *arg) {
    uint32_t i = (uint32_t)(uintptr_t)arg;
    while (!g_stop[i]) {
        g_where[i] = this_cpu()->index;
        cpu_pause();
    }
}

static uint32_t core_of(uint32_t cpu) { return g_cpus[cpu].core; }

/* Two cores of two CPUs each. */
int kt_smt_topology(void) {
    KT_CHECK(smp_cpu_count() == 4);
    uint32_t c0 = core_of(0), same = 0, other = 0;
    for (uint32_t i = 0; i < 4; i++) {
        if (core_of(i) == c0) same++;
        else other++;
    }
    KT_CHECK(same == 2 && other == 2);
    return 0;
}

/* Four spinners fill the CPUs while main sleeps; the two on spinner 0's
 * core are kept and the other two stopped, so the two left share one core
 * and the other core idles. They must end on both cores. */
int kt_smt_busy_threads_spread(void) {
    struct thread *t[SPINNERS];
    for (uint32_t i = 0; i < SPINNERS; i++) {
        g_stop[i] = 0;
        g_where[i] = ~0u;
        KT_CHECK((t[i] = thread_create("spinner", spinner, (void *)(uintptr_t)i)) != 0);
    }
    thread_sleep_ns(SETTLE_NS);
    /* keep two that share a core: the pair on one core */
    uint32_t keep_core = core_of(g_where[0]), kept = 0;
    for (uint32_t i = 0; i < SPINNERS; i++) {
        KT_CHECK(g_where[i] < smp_cpu_count());
        if (core_of(g_where[i]) == keep_core && kept < 2) kept++;
        else g_stop[i] = 1;
    }
    KT_CHECK(kept == 2);
    thread_sleep_ns(SPREAD_WAIT_NS);
    uint32_t a = ~0u, b = ~0u;
    for (uint32_t i = 0; i < SPINNERS; i++)
        if (!g_stop[i]) {
            if (a == ~0u) a = g_where[i];
            else b = g_where[i];
        }
    uint32_t spread = core_of(a) != core_of(b);
    for (uint32_t i = 0; i < SPINNERS; i++) g_stop[i] = 1;
    for (uint32_t i = 0; i < SPINNERS; i++) thread_join(t[i]);
    KT_CHECK(spread);
    return 0;
}
