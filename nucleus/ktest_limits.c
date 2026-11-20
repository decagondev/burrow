/* ktest_limits.c - BUG-0050: how many threads and address spaces may be
 * alive at once. CPython's regression tests ran six workers with thread
 * pools and children of their own, and the nucleus's fixed tables (64
 * threads for everything, kernel and Go included; 32 address spaces) ran
 * out: "can't start new thread". These tests hold far more than the old
 * limits at once and give every slot back. Never leave a thread or a space
 * behind: later tests in the suite count on free slots.
 * Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0050). */
#include "ktest.h"
#include "sched.h"
#include "uspace.h"
#include "frames.h"
#include "kprintf.h"

#define MANY_THREADS 300u   /* well past the old 64, inside THREADS_MAX */
#define MANY_SPACES  200u   /* well past the old 32, inside USPACE_MAX */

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
