/* ktest_boost.c - BUG-0273, suite "sched": a busy kernel thread keeps the
 * priority of a wake-up for one slice, not for as long as something else
 * wakes beside it. On CPU 0: a hog that was woken once and then spins, a
 * ticker that sleeps a millisecond at a time (Go's sysmon), and a plain
 * spinner, the victim. Every tick the ticker interrupts the hog. Before the
 * fix each interruption gave the hog a whole new slice of priority, so the
 * victim ran only when it starved; now the two share the CPU. The victim's
 * CPU time is its own count of short steps of the clock (a longer step is a
 * time it was switched out). Must leave no thread behind.
 * Docs: docs/living/BUGS_AND_MITIGATIONS.md BUG-0273. */
#include "ktest.h"
#include "sched.h"
#include "time.h"
#include "cpu.h"
#include "kprintf.h"

#define BOOST_RUN_NS    500000000ull    /* half a second */
#define BOOST_TICK_NS   1000000ull      /* the ticker's sleep */
#define BOOST_STEP_NS   200000ull       /* a longer step: it was not running */
#define BOOST_SHARE_MIN 25u             /* percent; half is fair between two */

static volatile int g_stop;
static volatile uint64_t g_victim_ns;

static void hog(void *arg) {
    (void)arg;
    thread_sleep_ns(BOOST_TICK_NS);     /* the one wake-up */
    while (!g_stop) cpu_pause();
}

static void ticker(void *arg) {
    (void)arg;
    while (!g_stop) thread_sleep_ns(BOOST_TICK_NS);
}

static void victim(void *arg) {
    (void)arg;
    uint64_t last = time_monotonic_ns();
    while (!g_stop) {
        uint64_t now = time_monotonic_ns();
        if (now - last < BOOST_STEP_NS) g_victim_ns += now - last;
        last = now;
    }
}

int kt_bug0273_boost_is_one_slice(void) {
    g_stop = 0;
    g_victim_ns = 0;
    struct thread *t[3];
    KT_CHECK((t[0] = thread_create_on("bug0273-hog", hog, 0, 0)) != 0);
    KT_CHECK((t[1] = thread_create_on("bug0273-tick", ticker, 0, 0)) != 0);
    KT_CHECK((t[2] = thread_create_on("bug0273-victim", victim, 0, 0)) != 0);
    uint64_t t0 = time_monotonic_ns();
    thread_sleep_ns(BOOST_RUN_NS);
    uint32_t share = (uint32_t)(g_victim_ns * 100 / (time_monotonic_ns() - t0));
    g_stop = 1;
    for (uint32_t i = 0; i < 3; i++) thread_join(t[i]);
    kprintf("[ktest] bug0273: a plain thread had %u%% of the CPU beside a busy woken one\n", share);
    KT_CHECK(share >= BOOST_SHARE_MIN);
    return 0;
}
