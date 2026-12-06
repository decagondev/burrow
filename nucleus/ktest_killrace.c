/* ktest_killrace.c - BUG-0153: two kills of one user thread. The kill that
 * did not own the join must not return before the thread has left its
 * address space's count, or the Go kernel's next step, freeing the space,
 * is refused with -EBUSY and the process's memory is never freed.
 * Never: leave a space or a kernel thread behind on failure. */
#include "ktest.h"
#include "ktest_nu.h"
#include "uthread.h"
#include "sched.h"
#include "errno.h"

#define RACE_ROUNDS 100

static volatile long g_victim;
static volatile int g_owner_done;

static void owner_kill(void *arg) {       /* the first kill: it owns the join */
    (void)arg;
    uthread_kill((uint64_t)g_victim);
    g_owner_done = 1;
}

/* One round: a kernel thread kills a ring-3 spinner; once its kill has begun,
 * this thread kills too and then frees the space at once, as exit does. */
static int one_round(void) {
    static const uint8_t spin[] = { 0xEB, 0xFE };             /* jmp $ */
    struct uproc p;
    KT_CHECK(uproc_new(&p, spin, sizeof spin, CODE_VA) == 0);
    long tid = nu(0x1020, p.as, CODE_VA, STACK_TOP, 0, 0);
    KT_CHECK(tid > 0);
    struct thread *t = thread_find((uint32_t)tid);
    KT_CHECK(t != 0);
    g_victim = tid;
    g_owner_done = 0;
    struct thread *k = thread_create("killer", owner_kill, 0);
    KT_CHECK(k != 0);
    while (!*(volatile int *)&t->killed && !g_owner_done) thread_yield();
    long second = nu(0x1023, tid, 0, 0, 0, 0);                /* joins the owner's kill */
    long freed = nu(0x1016, p.as, 0, 0, 0, 0);                /* exit frees the space next */
    thread_join(k);
    if (freed != 0) nu(0x1016, p.as, 0, 0, 0, 0);             /* clean up after the race */
    nu(0x1015, p.code, 1, 0, 0, 0);
    nu(0x1015, p.stack, 1, 0, 0, 0);
    KT_CHECK(second == 0 || second == -ESRCH);
    KT_CHECK(freed == 0);
    return 0;
}

int kt_bug0153_second_kill_waits_for_the_count(void) {
    for (int i = 0; i < RACE_ROUNDS; i++)
        if (one_round() != 0) return -1;
    return 0;
}
