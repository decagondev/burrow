/* ktest_sched.c - threads: cooperative alternation, preemption, sleeping,
 * per-thread FS_BASE, guard pages. */
#include "fpu.h"
#include "ktest.h"
#include "sched.h"
#include "time.h"
#include "trap.h"
#include "cpu.h"
#include "kprintf.h"
#include "smp.h"
#include "spinlock.h"

#define MSR_FS_BASE 0xC0000100u

static volatile char g_log[32];
static volatile unsigned g_len;
static volatile char g_turn;

/* Waits (yielding) for its turn, so preemption cannot reorder the steps. */
static void pinger(void *arg) {
    char c = (char)(uintptr_t)arg;
    for (int i = 0; i < 5; i++) {
        while (g_turn != c) thread_yield();
        kprintf("[ktest] %s %d\n", c == 'A' ? "ping" : "pong", i);
        g_log[g_len++] = c;
        g_turn = c == 'A' ? 'B' : 'A';
        thread_yield();
    }
}

/* Two threads hand the CPU back and forth with thread_yield 5 times each. */
int kt_sched_ping_pong(void) {
    g_len = 0;
    g_turn = 'A';
    struct thread *a = thread_create("ping", pinger, (void *)'A');
    struct thread *b = thread_create("pong", pinger, (void *)'B');
    KT_CHECK(a && b);
    thread_join(a);
    thread_join(b);
    KT_CHECK(g_len == 10);
    for (unsigned i = 0; i < 10; i++) KT_CHECK(g_log[i] == (i % 2 ? 'B' : 'A'));
    return 0;
}

static volatile int g_flag;

static void spinner(void *arg) {           /* never yields: only preemption lets others run */
    (void)arg;
    while (!g_flag) { }
}
static void setter(void *arg) {
    (void)arg;
    g_flag = 1;
}

int kt_sched_preempts(void) {
    g_flag = 0;
    uint64_t switches = sched_switch_count();
    struct thread *s = thread_create("spinner", spinner, 0);
    struct thread *t = thread_create("setter", setter, 0);
    KT_CHECK(s && t);
    thread_join(s);                         /* finishes only if setter got CPU time */
    thread_join(t);
    KT_CHECK(g_flag == 1);
    KT_CHECK(sched_switch_count() > switches);
    return 0;
}

static volatile uint64_t g_fs_seen[2];

static void fs_checker(void *arg) {
    uint64_t want = (uint64_t)(uintptr_t)arg;
    thread_set_fs_base(thread_current(), want);
    for (int i = 0; i < 20; i++) {
        if (rdmsr(MSR_FS_BASE) != want) return;  /* lost across a switch: PIT-22 */
        thread_sleep_ns(1000000);           /* 1 ms: forces switches both ways */
    }
    g_fs_seen[want == 0x1000 ? 0 : 1] = want;
}

/* Sleep wakes on time, and FS_BASE follows the thread (PIT-22). */
int kt_sched_sleep_and_fs_base(void) {
    g_fs_seen[0] = g_fs_seen[1] = 0;
    uint64_t t0 = time_monotonic_ns();
    struct thread *a = thread_create("fs-a", fs_checker, (void *)0x1000);
    struct thread *b = thread_create("fs-b", fs_checker, (void *)0x2000);
    KT_CHECK(a && b);
    thread_join(a);
    thread_join(b);
    uint64_t ms = (time_monotonic_ns() - t0) / 1000000;
    KT_CHECK(g_fs_seen[0] == 0x1000 && g_fs_seen[1] == 0x2000);
    KT_CHECK(ms >= 19 && ms < 200);
    KT_CHECK(rdmsr(MSR_FS_BASE) == 0);      /* main's own FS_BASE is back */
    return 0;
}

static volatile int g_guard_hit;

static void guard_prober(void *arg) {
    (void)arg;
    struct thread *me = thread_current();
    uint64_t v;
    g_guard_hit = probe_read64(me->kstack_bottom - 8, &v) == -1 && trap_last.vector == VEC_PF;
}

/* The page under every kernel stack is a guard: touching it faults. */
int kt_sched_stack_guard(void) {
    g_guard_hit = 0;
    struct thread *t = thread_create("guard", guard_prober, 0);
    KT_CHECK(t);
    thread_join(t);
    KT_CHECK(g_guard_hit);
    return 0;
}

extern void ktest_set_xmm0(uint64_t v);
extern uint64_t ktest_get_xmm0(void);
static volatile int g_xmm_ok[2];

static void xmm_holder(void *arg) {
    uint64_t want = (uint64_t)(uintptr_t)arg;
    ktest_set_xmm0(want);
    for (int i = 0; i < 50; i++) {
        thread_yield();                       /* the other thread loads its own xmm0 */
        if (i % 10 == 0) thread_sleep_ns(1000000);
        if (ktest_get_xmm0() != want) return;
    }
    g_xmm_ok[want == 0x1111222233334444ull ? 0 : 1] = 1;
}

extern void ktest_set_ymm0_hi(uint64_t v);
extern uint64_t ktest_get_ymm0_hi(void);
static volatile int g_ymm_ok[2];

static void ymm_holder(void *arg) {
    uint64_t want = (uint64_t)(uintptr_t)arg;
    ktest_set_ymm0_hi(want);
    for (int i = 0; i < 50; i++) {
        thread_yield();                       /* the other thread loads its own ymm0 */
        if (i % 10 == 0) thread_sleep_ns(1000000);
        if (ktest_get_ymm0_hi() != want) return;
    }
    g_ymm_ok[want == 0x1212343456567878ull ? 0 : 1] = 1;
}

/* W20-S03: with XSAVE, two threads keep different upper halves of ymm0
 * (FXSAVE would lose them: they are AVX state). */
int kt_avx_state_per_thread(void) {
    KT_CHECK(g_fpu_xsave && fpu_has_avx());
    g_ymm_ok[0] = g_ymm_ok[1] = 0;
    ktest_set_ymm0_hi(0xbeef);
    struct thread *a = thread_create("ymm-a", ymm_holder, (void *)0x1212343456567878ull);
    struct thread *b = thread_create("ymm-b", ymm_holder, (void *)0x9a9abcbcdedef0f0ull);
    KT_CHECK(a && b);
    thread_join(a);
    thread_join(b);
    KT_CHECK(g_ymm_ok[0] && g_ymm_ok[1]);
    KT_CHECK(ktest_get_ymm0_hi() == 0xbeef);  /* main's value survived too */
    return 0;
}

/* Two threads with different xmm0 values keep them across switches. */
int kt_sse_state_per_thread(void) {
    g_xmm_ok[0] = g_xmm_ok[1] = 0;
    ktest_set_xmm0(0xdead);
    struct thread *a = thread_create("xmm-a", xmm_holder, (void *)0x1111222233334444ull);
    struct thread *b = thread_create("xmm-b", xmm_holder, (void *)0x5555666677778888ull);
    KT_CHECK(a && b);
    thread_join(a);
    thread_join(b);
    KT_CHECK(g_xmm_ok[0] && g_xmm_ok[1]);
    KT_CHECK(ktest_get_xmm0() == 0xdead);     /* main's value survived too */
    return 0;
}

/* BUG-0023: two joins of one thread. The second join of a reaped thread
 * returns (it used to wait for ever on the freed slot), and two threads
 * joining one target at once both return with its stack freed once (a
 * second free would panic in frames.c's double-free check). */
static struct thread *volatile g_target;
static volatile int g_joined;

static void napper(void *arg) { (void)arg; thread_sleep_ns(20000000); }
static void joiner(void *arg) {
    (void)arg;
    thread_join(g_target);
    __atomic_fetch_add(&g_joined, 1, __ATOMIC_SEQ_CST);
}

int kt_bug0023_join_twice(void) {
    struct thread *t = thread_create("once", napper, 0);
    KT_CHECK(t);
    thread_join(t);
    thread_join(t);                           /* already reaped: returns at once */
    g_joined = 0;
    g_target = thread_create("target", napper, 0);
    struct thread *a = thread_create("join-a", joiner, 0), *b = thread_create("join-b", joiner, 0);
    KT_CHECK(g_target && a && b);
    thread_join(a);
    thread_join(b);
    KT_CHECK(g_joined == 2);
    return 0;
}

/* BUG-0059: a woken thread runs at the next tick, not after every busy
 * thread's 10 ms slice. Two more spinners than CPUs; main (on CPU 0) sleeps
 * 1 ms ten times, and no wake-up may come more than 5 ms late. */
#define WAKE_SPINNERS_EXTRA 2u
#define WAKE_ROUNDS         10u
#define WAKE_SLEEP_NS       1000000ull
#define WAKE_LATE_MAX_NS    5000000ull
static volatile int g_spin_stop;
static void busy(void *arg) { (void)arg; while (!g_spin_stop) cpu_pause(); }

int kt_bug0059_wake_runs_at_next_tick(void) {
    uint32_t n = smp_cpu_count() + WAKE_SPINNERS_EXTRA;
    struct thread *spin[8 + WAKE_SPINNERS_EXTRA];
    if (n > sizeof spin / sizeof spin[0]) n = sizeof spin / sizeof spin[0];
    g_spin_stop = 0;
    for (uint32_t i = 0; i < n; i++) KT_CHECK((spin[i] = thread_create("busy", busy, 0)) != 0);
    thread_sleep_ns(20 * WAKE_SLEEP_NS);           /* every spinner is running or queued */
    uint64_t late_max = 0;
    for (uint32_t r = 0; r < WAKE_ROUNDS; r++) {
        uint64_t t0 = time_monotonic_ns();
        thread_sleep_ns(WAKE_SLEEP_NS);
        uint64_t late = time_monotonic_ns() - t0 - WAKE_SLEEP_NS;
        if (late > late_max) late_max = late;
    }
    g_spin_stop = 1;
    for (uint32_t i = 0; i < n; i++) thread_join(spin[i]);
    kprintf("[ktest] wake-up at most %u us late with %u spinners\n", (unsigned)(late_max / 1000), n);
    KT_CHECK(late_max <= WAKE_LATE_MAX_NS);
    return 0;
}

/* BUG-0059's other half: woken threads go first, but never for ever. Two
 * pairs of wakers per CPU hand the CPU to each other (spin a fifth of a tick,
 * wake the partner, block), so a woken thread is always waiting; a plain
 * spinner must still get the CPU at least every 100 ms over half a second.
 * The wait is counted in the wakers' turns (BUG-0279): when the host takes
 * the CPUs away from the whole guest, the clock runs on and the turns do not.
 * A wait is 2 ms at most, so a wake-up lost between the two never stops them. */
#define STARVE_WAKERS_PER_CPU 4u
#define STARVE_SPIN_NS        200000ull
#define STARVE_BLOCK_NS       2000000ull
#define STARVE_RUN_NS         500000000ull
#define STARVE_GAP_MAX_NS     100000000ull
#define STARVE_STEP_NS        100000ull      /* a longer step of the clock: it was switched out */
#define STARVE_RAN_MIN_NS     1000000ull
static volatile uint64_t g_starve_gap, g_starve_seen, g_starve_turns, g_starve_ran, g_starve_from;
static uint64_t g_waker_turns;
static uint32_t g_wakers_done, g_wakers_started;
static struct thread *volatile g_wakers[8 * STARVE_WAKERS_PER_CPU];
static void waker(void *arg) {
    uint32_t me = (uint32_t)(uintptr_t)arg;
    __atomic_fetch_add(&g_wakers_started, 1, __ATOMIC_SEQ_CST);
    while (!g_spin_stop) {
        uint64_t until = time_monotonic_ns() + STARVE_SPIN_NS;
        while (time_monotonic_ns() < until) cpu_pause();
        __atomic_fetch_add(&g_waker_turns, 1, __ATOMIC_RELAXED);
        struct thread *partner = g_wakers[me ^ 1];
        if (partner) thread_wake(partner);
        uint64_t f = irq_save();
        thread_block(STARVE_BLOCK_NS);
        irq_restore(f);
    }
    /* Last touch of anything shared: no waker is joined (and freed) until
     * every one has stopped waking its partner. */
    __atomic_fetch_add(&g_wakers_done, 1, __ATOMIC_SEQ_CST);
}
static void watched(void *arg) {
    (void)arg;
    uint64_t last = g_starve_from, last_turns = 0;   /* the wait for its first turn counts */
    int stop;
    do {
        stop = g_spin_stop;             /* once more after it: a wait to the very end counts */
        uint64_t now = time_monotonic_ns(), turns = __atomic_load_n(&g_waker_turns, __ATOMIC_RELAXED);
        if (now - last > g_starve_gap) g_starve_gap = now - last;
        if (now - last < STARVE_STEP_NS) g_starve_ran += now - last;
        if (turns - last_turns > g_starve_turns) g_starve_turns = turns - last_turns;
        last = now;
        last_turns = turns;
        g_starve_seen++;
    } while (!stop);
}

int kt_bug0059_woken_never_starve(void) {
    uint32_t n = smp_cpu_count() * STARVE_WAKERS_PER_CPU;
    struct thread *w[8 * STARVE_WAKERS_PER_CPU];
    if (n > sizeof w / sizeof w[0]) n = sizeof w / sizeof w[0];
    g_spin_stop = 0;
    g_starve_gap = 0;
    g_starve_seen = 0;
    g_starve_turns = g_waker_turns = g_starve_ran = 0;
    g_wakers_done = g_wakers_started = 0;
    for (uint32_t i = 0; i < n; i++) g_wakers[i] = 0;
    for (uint32_t i = 0; i < n; i++) KT_CHECK((g_wakers[i] = w[i] = thread_create("waker", waker, (void *)(uintptr_t)i)) != 0);
    /* a new waker waits as the watched thread does: let each have its first turn */
    while (__atomic_load_n(&g_wakers_started, __ATOMIC_SEQ_CST) < n) thread_sleep_ns(STARVE_BLOCK_NS);
    g_starve_from = time_monotonic_ns();
    __atomic_store_n(&g_waker_turns, 0, __ATOMIC_RELAXED);
    struct thread *s = thread_create("watched", watched, 0);
    KT_CHECK(s != 0);
    thread_sleep_ns(STARVE_RUN_NS);
    g_spin_stop = 1;
    thread_join(s);
    while (__atomic_load_n(&g_wakers_done, __ATOMIC_SEQ_CST) < n) thread_sleep_ns(STARVE_BLOCK_NS);
    for (uint32_t i = 0; i < n; i++) thread_join(w[i]);
    for (uint32_t i = 0; i < n; i++) g_wakers[i] = 0;
    uint64_t turns_ns = g_starve_turns * STARVE_SPIN_NS / smp_cpu_count();
    kprintf("[ktest] a busy thread waited at most %u ms beside %u wakers, %u ms of their turns on each CPU, and ran %u us\n",
            (unsigned)(g_starve_gap / 1000000), n, (unsigned)(turns_ns / 1000000), (unsigned)(g_starve_ran / 1000));
    KT_CHECK(g_starve_seen > 0 && turns_ns <= STARVE_GAP_MAX_NS);
    KT_CHECK(g_starve_ran >= STARVE_RAN_MIN_NS);    /* BUG-0279: turns of its own, not glimpses of the CPU */
    return 0;
}
