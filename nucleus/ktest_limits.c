/* ktest_limits.c - BUG-0050, BUG-0156: how many threads and address spaces may be
 * alive at once. CPython's regression tests ran six workers with thread
 * pools and children of their own, and the nucleus's fixed tables (64
 * threads for everything, kernel and Go included; 32 address spaces) ran
 * out: "can't start new thread". These tests hold far more than the old
 * limits at once and give every slot back. Never leave a thread or a space
 * behind: later tests in the suite count on free slots. BUG-0156: six JVMs
 * under jtreg ran out of the 512 that followed; the table left the nucleus's
 * window and the scheduler visits only runnable slots.
 * Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0050, BUG-0156). */
#include "ktest.h"
#include "sched.h"
#include "uspace.h"
#include "frames.h"
#include "kprintf.h"
#include "time.h"
#include "futex.h"

#define MANY_THREADS 300u   /* well past the old 64, inside THREADS_MAX */
#define MANY_SPACES  200u   /* well past the old 32, inside USPACE_MAX */
#define LOTS_THREADS 1500u  /* well past the old 512 (BUG-0156), inside THREADS_MAX */

static volatile int g_go;
static volatile unsigned g_ran;

static void waiter(void *arg) {
    (void)arg;
    while (!g_go) thread_yield();
    __atomic_fetch_add(&g_ran, 1, __ATOMIC_SEQ_CST);
}

static struct thread *g_many[MANY_THREADS];

int kt_bug0050_many_threads(void) {
    g_go = 0;
    g_ran = 0;
    unsigned made = 0;
    while (made < MANY_THREADS && (g_many[made] = thread_create("many", waiter, 0)) != 0) made++;
    g_go = 1;
    for (unsigned i = 0; i < made; i++) thread_join(g_many[i]);
    if (made != MANY_THREADS) kprintf("[ktest] made %u threads of %u\n", made, MANY_THREADS);
    KT_CHECK(made == MANY_THREADS);
    KT_CHECK(g_ran == MANY_THREADS);
    return 0;
}

static long g_spaces_made[MANY_SPACES];

int kt_bug0050_many_spaces(void) {
    uint64_t free0 = frames_free_count();
    unsigned made = 0;
    while (made < MANY_SPACES && (g_spaces_made[made] = uspace_create()) > 0) made++;
    int destroyed = 1;
    for (unsigned i = 0; i < made; i++) destroyed &= uspace_destroy((uint64_t)g_spaces_made[i]) == 0;
    KT_CHECK(made == MANY_SPACES);
    KT_CHECK(destroyed);
    KT_CHECK(frames_free_count() == free0);
    return 0;
}

static uint32_t g_gate;   /* 0 closed, 1 open: the sleepers' futex */

/* Blocked on the gate with a long timeout, as an idle JVM thread waits: a
 * timed slot, neither runnable nor waking, until one wake opens the gate. */
static void sleeper(void *arg) {
    (void)arg;
    while (!__atomic_load_n(&g_gate, __ATOMIC_ACQUIRE)) futex_wait(&g_gate, 0, 10000000000ull);
    __atomic_fetch_add(&g_ran, 1, __ATOMIC_SEQ_CST);
}

static struct thread *g_lots[LOTS_THREADS];
static uint32_t g_lots_id[LOTS_THREADS];

/* BUG-0156: 1500 threads alive at once, each found by its id, blocked with
 * a timeout (the timed slots) until one futex wake opens the gate, all run
 * and joined, none found after. */
int kt_bug0156_thousands_of_threads(void) {
    g_gate = 0;
    g_ran = 0;
    uint64_t t0 = time_monotonic_ns();
    unsigned made = 0;
    while (made < LOTS_THREADS && (g_lots[made] = thread_create("lots", sleeper, 0)) != 0) {
        g_lots_id[made] = thread_id(g_lots[made]);
        made++;
    }
    int found = 1;
    for (unsigned i = 0; i < made; i++) found &= thread_find(g_lots_id[i]) == g_lots[i];
    __atomic_store_n(&g_gate, 1, __ATOMIC_RELEASE);
    futex_wake(&g_gate, LOTS_THREADS);
    for (unsigned i = 0; i < made; i++) thread_join(g_lots[i]);
    int gone = 1;
    for (unsigned i = 0; i < made; i++) gone &= thread_find(g_lots_id[i]) == 0;
    kprintf("[ktest] %u threads made, run and joined in %llu ms\n", made,
            (unsigned long long)((time_monotonic_ns() - t0) / 1000000));
    if (made != LOTS_THREADS) kprintf("[ktest] made %u threads of %u\n", made, LOTS_THREADS);
    KT_CHECK(made == LOTS_THREADS);
    KT_CHECK(found);
    KT_CHECK(g_ran == LOTS_THREADS);
    KT_CHECK(gone);
    return 0;
}
