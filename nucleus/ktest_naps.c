/* ktest_naps.c - how long the Go runtime waits for a P (W61-S07): its nap of
 * 3 us is no tick long (BUG-0346), and the dispatcher, waiting with the only
 * P, can be made to come back with no request (BUG-0347). */
#include "ktest.h"
#include "ktest_nu.h"
#include "shim.h"
#include "sched.h"
#include "time.h"
#include "kprintf.h"

#define NAPS       100u
#define NAP_NS     3000
#define NAPS_MAX_NS 20000000ull                /* 200 us each; by ticks they took 1 ms and more */
#define LATER_NS   5000000ull

int kt_bug0346_short_naps(void) {
    const int64_t nap[2] = { 0, NAP_NS };
    uint64_t t0 = time_monotonic_ns();
    for (uint32_t i = 0; i < NAPS; i++) KT_CHECK(nu(SYS_nanosleep, (long)nap, 0, 0, 0, 0) == 0);
    uint64_t took = time_monotonic_ns() - t0;
    kprintf("[ktest] bug0346: %u naps of %u ns in %llu us\n", NAPS, NAP_NS, (unsigned long long)(took / 1000));
    KT_CHECK(took >= (uint64_t)NAPS * NAP_NS && took < NAPS_MAX_NS);
    return 0;
}

static void kicker(void *arg) {
    (void)arg;
    thread_sleep_ns(LATER_NS);
    nu(NU_syscall_kick, 0, 0, 0, 0, 0);
}

int kt_bug0347_kick(void) {
    KT_CHECK(nu(NU_syscall_kick, 0, 0, 0, 0, 0) == 0);
    KT_CHECK(nu(NU_syscall_wait, (long)g_req, 1, 0, 0, 0) == 0);    /* kicked before it waited */
    struct thread *t = thread_create("bug0347-kick", kicker, 0);
    KT_CHECK(t != 0);
    uint64_t t0 = time_monotonic_ns();
    KT_CHECK(nu(NU_syscall_wait, (long)g_req, 1, 0, 0, 0) == 0);    /* ...and while it did, once */
    KT_CHECK(time_monotonic_ns() - t0 >= LATER_NS / 2);
    thread_join(t);
    return 0;
}
