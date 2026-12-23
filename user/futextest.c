/* futextest.c - futex calls whose answer needs no wait, beside those that
 * do (W55-S03): the nucleus answers a wake nobody waits for and a wait whose
 * word has changed by itself, and must never do so when it is wrong. Their
 * answers and errors, one lock and one condition fought over by six threads
 * with nothing but futexes (a wake lost anywhere hangs it, and alarm ends
 * it), waiters moved by a requeue, and waits that end by a timeout or a
 * signal; and that Burrow answers the first kind without its Go kernel.
 * Usage: futextest. Prints "futextest: <case> ok|FAIL", then
 * "futextest: ok" or "futextest: FAIL". Run on the host's Linux and on
 * Burrow. Docs: docs/04-plan/waves/WAVE-55-fewer-requests.md. */
#define _GNU_SOURCE
#include <errno.h>
#include <linux/futex.h>
#include <pthread.h>
#include <sched.h>
#include <signal.h>
#include <stdatomic.h>
#include <stdint.h>
#include <stdio.h>
#include <sys/mman.h>
#include <sys/syscall.h>
#include <sys/utsname.h>
#include <time.h>
#include <unistd.h>

#define THREADS 6
#define ROUNDS  4000

static int failures;

#define NEED(x) do { if (!(x)) { printf("futextest: line %d: errno %d\n", __LINE__, errno); fflush(stdout); return 1; } } while (0)

static long futex(void *word, int op, uint32_t val, const void *timeout, void *word2, uint32_t val3) {
    return syscall(SYS_futex, word, op, val, timeout, word2, val3);
}

static long wait_on(atomic_uint *w, uint32_t val) { return futex(w, FUTEX_WAIT_PRIVATE, val, 0, 0, 0); }
static long wake(atomic_uint *w, int n) { return futex(w, FUTEX_WAKE_PRIVATE, n, 0, 0, 0); }

#define ERR(call, e) (errno = 0, (call) == -1 && errno == (e))

static int c_answers(void) {
    atomic_uint pair[2] = { 5, 6 };
    struct timespec ok = { 5, 0 }, bad = { 1, 1000000000 };
    uint8_t *none = mmap(0, 4096, PROT_NONE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
    uint8_t *lazy = mmap(0, 4096, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
    for (int i = 0; i < 3; i++) {       /* the first call is Go's, the next the nucleus's */
        NEED(wake(&pair[0], 1) == 0 && wake(&pair[1], 1 << 30) == 0);
        NEED(futex(&pair[0], FUTEX_WAKE_BITSET_PRIVATE, 1, 0, 0, 1) == 0);
        NEED(ERR(futex(&pair[0], FUTEX_WAKE_BITSET_PRIVATE, 1, 0, 0, 0), EINVAL));
        NEED(ERR(futex((char *)pair + 2, FUTEX_WAKE_PRIVATE, 1, 0, 0, 0), EINVAL));
        NEED(ERR(wait_on(&pair[0], 6), EAGAIN) && ERR(wait_on(&pair[1], 5), EAGAIN));
        NEED(ERR(futex(&pair[1], FUTEX_WAIT_PRIVATE, 5, &ok, 0, 0), EAGAIN));
        NEED(ERR(futex(&pair[1], FUTEX_WAIT_PRIVATE, 5, &bad, 0, 0), EINVAL));
        NEED(ERR(futex(&pair[1], FUTEX_WAIT_PRIVATE, 5, none, 0, 0), EFAULT));
        NEED(ERR(futex(&pair[1], FUTEX_WAIT_BITSET_PRIVATE, 5, 0, 0, 4), EAGAIN));
        NEED(ERR(futex(&pair[1], FUTEX_WAIT_BITSET_PRIVATE, 5, 0, 0, 0), EINVAL));
        NEED(ERR(futex(none, FUTEX_WAIT_PRIVATE, 5, 0, 0, 0), EFAULT));
        NEED(ERR(futex(lazy, FUTEX_WAIT_PRIVATE, 5, 0, 0, 0), EAGAIN));
        madvise(lazy, 4096, MADV_DONTNEED);
    }
    return 0;
}

/* A lock whose waiters sleep: 0 free, 1 held, 2 held and waited for. */
static atomic_uint lock_word;
static void lock(void) {
    unsigned was = 0;
    if (atomic_compare_exchange_strong(&lock_word, &was, 1)) return;
    if (was != 2) was = atomic_exchange(&lock_word, 2);
    while (was != 0) {
        wait_on(&lock_word, 2);
        was = atomic_exchange(&lock_word, 2);
    }
}
static void unlock(void) {
    if (atomic_exchange(&lock_word, 0) == 2) wake(&lock_word, 1);
}

static long counter;
static void *add_up(void *arg) {
    for (int i = 0; i < ROUNDS; i++) {
        lock();
        counter++;
        unlock();
        if (i % 512 == 0) sched_yield();
    }
    return arg;
}

static int c_lock(void) {
    pthread_t t[THREADS];
    for (int i = 0; i < THREADS; i++) NEED(pthread_create(&t[i], 0, add_up, 0) == 0);
    for (int i = 0; i < THREADS; i++) pthread_join(t[i], 0);
    NEED(counter == (long)THREADS * ROUNDS && lock_word == 0);
    return 0;
}

/* A token goes round: each thread waits for its number, passes it on, and
 * wakes everyone whether or not anyone sleeps. */
static atomic_uint token;
static void *pass_on(void *arg) {
    unsigned me = (unsigned)(uintptr_t)arg, now;
    for (int i = 0; i < ROUNDS / 4; i++) {
        while ((now = atomic_load(&token)) % THREADS != me) wait_on(&token, now);
        atomic_store(&token, now + 1);
        wake(&token, 1 << 30);
    }
    return 0;
}

static int c_ring(void) {
    pthread_t t[THREADS];
    for (uintptr_t i = 0; i < THREADS; i++) NEED(pthread_create(&t[i], 0, pass_on, (void *)i) == 0);
    for (int i = 0; i < THREADS; i++) pthread_join(t[i], 0);
    NEED(token == THREADS * (ROUNDS / 4));
    return 0;
}

static atomic_uint from_word, to_word, awake;
static void *sleep_once(void *arg) {
    while (wait_on(&from_word, 0) != 0 && errno == EINTR) {}
    atomic_fetch_add(&awake, 1);
    return arg;
}

static void nap_ms(int ms) {
    struct timespec t = { 0, ms * 1000000L };
    nanosleep(&t, 0);
}

static int c_requeue(void) {
    pthread_t t[4];
    for (int i = 0; i < 4; i++) NEED(pthread_create(&t[i], 0, sleep_once, 0) == 0);
    long moved = 0;
    while (moved < 4) {                 /* until each has slept: none woken, all moved */
        long n = futex(&from_word, FUTEX_CMP_REQUEUE_PRIVATE, 0, (void *)100, &to_word, 0);
        NEED(n >= 0);
        moved += n;
        nap_ms(1);
    }
    NEED(wake(&from_word, 100) == 0 && awake == 0);
    NEED(wake(&to_word, 1) == 1 && wake(&to_word, 100) == 3 && wake(&to_word, 1) == 0);
    for (int i = 0; i < 4; i++) pthread_join(t[i], 0);
    NEED(awake == 4);
    return 0;
}

static void on_usr1(int sig) { (void)sig; }
static atomic_uint sig_word, sig_errno;
static void *sleep_for_signal(void *arg) {
    if (wait_on(&sig_word, 0) == -1) sig_errno = errno;
    return arg;
}

static int c_given_up(void) {
    struct timespec ms = { 0, 5000000 };
    for (int i = 0; i < 5; i++) {
        NEED(ERR(futex(&sig_word, FUTEX_WAIT_PRIVATE, 0, &ms, 0, 0), ETIMEDOUT));
        NEED(wake(&sig_word, 1) == 0);
    }
    struct sigaction sa = { .sa_handler = on_usr1 };    /* no SA_RESTART */
    sigaction(SIGUSR1, &sa, 0);
    pthread_t t;
    NEED(pthread_create(&t, 0, sleep_for_signal, 0) == 0);
    while (sig_errno == 0) {
        pthread_kill(t, SIGUSR1);
        nap_ms(2);
    }
    pthread_join(t, 0);
    NEED(sig_errno == EINTR && wake(&sig_word, 1) == 0);
    return 0;
}

/* A shared word's sleeper is found by a shared wake only, as ever. */
static atomic_uint *shared_word;
static void *sleep_shared(void *arg) {
    while (futex(shared_word, FUTEX_WAIT, 0, 0, 0, 0) == -1 && errno == EINTR) {}
    return arg;
}

static int c_shared(void) {
    shared_word = mmap(0, 4096, PROT_READ | PROT_WRITE, MAP_SHARED | MAP_ANONYMOUS, -1, 0);
    NEED(shared_word != MAP_FAILED);
    pthread_t t;
    NEED(pthread_create(&t, 0, sleep_shared, 0) == 0);
    nap_ms(20);
    NEED(wake(shared_word, 1) == 0);
    while (futex(shared_word, FUTEX_WAKE, 1, 0, 0, 0) == 0) nap_ms(1);
    pthread_join(t, 0);
    return 0;
}

static long now_ns(void) {
    struct timespec t;
    clock_gettime(CLOCK_MONOTONIC, &t);
    return t.tv_sec * 1000000000L + t.tv_nsec;
}

/* The nucleus answers: a wake nobody waits for costs less than half of a
 * call the Go kernel answers (the best of ten hundreds each). Linux has no
 * such difference, so there it only runs. */
static int c_quick(void) {
    atomic_uint w = 0;
    long best_wake = 1L << 60, best_asked = 1L << 60;
    for (int i = 0; i < 10; i++) {
        long t0 = now_ns();
        for (int k = 0; k < 100; k++) wake(&w, 1);
        long t1 = now_ns();
        for (int k = 0; k < 100; k++) syscall(SYS_getppid);
        long t2 = now_ns();
        if (t1 - t0 < best_wake) best_wake = t1 - t0;
        if (t2 - t1 < best_asked) best_asked = t2 - t1;
    }
    struct utsname u;
    uname(&u);
    if (u.release[0] != '0') return 0;
    printf("futextest: a wake %ld ns, getppid %ld ns\n", best_wake / 100, best_asked / 100);
    NEED(best_wake * 2 < best_asked);
    return 0;
}

static void run(const char *name, int (*fn)(void)) {
    int bad = fn();
    failures += bad;
    printf("futextest: %s %s\n", name, bad ? "FAIL" : "ok");
    fflush(stdout);
}

int main(void) {
    alarm(60);                          /* a lost wake-up ends here */
    run("answers", c_answers);
    run("lock", c_lock);
    run("ring", c_ring);
    run("requeue", c_requeue);
    run("given-up", c_given_up);
    run("shared", c_shared);
    run("quick", c_quick);
    printf("futextest: %s\n", failures ? "FAIL" : "ok");
    return failures != 0;
}
