/* rtmemory.c - the memory tricks managed runtimes play, checked against
 * Linux's answers (W44-S03; user/rtpatterns.c has S01's faults). Cases:
 * reserve: 256 GiB of PROT_NONE reserved with MAP_NORESERVE (VmRSS no
 *   higher), pieces
 *   committed with mprotect far apart, written, given back with
 *   MADV_DONTNEED (they read zero), and the whole unmapped, as .NET and
 *   HotSpot reserve their heaps; madvise's answers runtimes probe with.
 * doublemap: one memfd mapped writable at one address and executable at
 *   another (.NET's W^X double mapping): code written through the first
 *   runs through the second, rewritten after membarrier's SYNC_CORE.
 * barrier: membarrier's PRIVATE_EXPEDITED as an asymmetric fence: a thread
 *   on another CPU stores then loads with only a compiler barrier, the
 *   main thread stores, calls membarrier and loads; both loads may never
 *   miss the other's store (store-load reordering is what x86 allows
 *   without a fence). `rtmemory nobarrier` counts the misses without the
 *   call instead, to show the test can fail.
 * safepoint: a polling page that threads read in a loop, made PROT_NONE so
 *   each stops in its SIGSEGV handler (si_addr the page, SEGV_ACCERR) until
 *   the page is readable again, then resumes past the poll, as HotSpot's
 *   safepoints did; 50 rounds with four threads.
 * Each case prints "rtmemory: <case> ok", then "rtmemory: ok"; a failed
 * check prints FAIL and exits 1. Runs on the host's Linux and on Burrow
 * (make ports-smoke). Must never leave a thread spinning or memory mapped
 * writable and executable at one address.
 * Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S03). */
#define _GNU_SOURCE
#include <errno.h>
#include <pthread.h>
#include <sched.h>
#include <signal.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/syscall.h>
#include <ucontext.h>
#include <unistd.h>

#define MB_QUERY 0
#define MB_PRIVATE (1 << 3)
#define MB_REG_PRIVATE (1 << 4)
#define MB_PRIVATE_SYNC (1 << 5)
#define MB_REG_PRIVATE_SYNC (1 << 6)
#define MADV_POPULATE_WRITE_ 23
#define GIB (1ull << 30)
#define POLL_THREADS 4
#define POLL_ROUNDS 50
#define BARRIER_ROUNDS 5000
#define NOBARRIER_ROUNDS 200000

static void fail(const char *what) {
    printf("rtmemory: FAIL %s (errno %d)\n", what, errno);
    exit(1);
}

static long membarrier(int cmd) { return syscall(SYS_membarrier, cmd, 0, 0); }

/* VmRSS from /proc/self/status, in kB (-1: not found). */
static long rss_kb(void) {
    FILE *f = fopen("/proc/self/status", "r");
    char line[128];
    long kb = -1;
    while (f && fgets(line, sizeof line, f))
        if (sscanf(line, "VmRSS: %ld kB", &kb) == 1) break;
    if (f) fclose(f);
    return kb;
}

static void reserve(void) {
    size_t size = 256 * GIB;
    long rss0 = rss_kb();
    char *base = mmap(0, size, PROT_NONE, MAP_PRIVATE | MAP_ANONYMOUS | MAP_NORESERVE, -1, 0);
    if (base == MAP_FAILED) fail("reserve: mmap 256 GiB PROT_NONE");
    if (rss0 < 0 || rss_kb() > rss0 + 1024) fail("reserve: the reservation alone costs no resident memory");
    size_t at[] = {0, 100 * GIB, 255 * GIB};
    for (int i = 0; i < 3; i++) {
        char *p = base + at[i];
        if (mprotect(p, 1 << 20, PROT_READ | PROT_WRITE)) fail("reserve: mprotect a 1 MiB piece");
        memset(p, 'a' + i, 1 << 20);
    }
    if (madvise(base + at[1], 1 << 20, MADV_DONTNEED)) fail("reserve: MADV_DONTNEED");
    if (base[at[1]] != 0 || base[at[1] + (1 << 20) - 1] != 0 || base[at[2]] != 'c') fail("reserve: contents after DONTNEED");
    if (madvise(base, size, MADV_DONTDUMP) || madvise(base, size, MADV_DONTFORK) || madvise(base, size, MADV_DOFORK))
        fail("reserve: DONTDUMP and DONTFORK over the reservation");
    if (madvise(0, 0, MADV_POPULATE_WRITE_)) fail("reserve: HotSpot's POPULATE_WRITE probe");
    if (madvise(base + at[0], 1 << 20, MADV_POPULATE_WRITE_)) fail("reserve: POPULATE_WRITE of a piece");
    if (madvise(0, 4096, 99) != -1 || errno != EINVAL) fail("reserve: an unknown advice is EINVAL");
    if (mprotect(base, size, PROT_NONE)) fail("reserve: mprotect the whole PROT_NONE again");
    if (munmap(base, size)) fail("reserve: munmap 256 GiB");
    printf("rtmemory: reserve ok\n");
}

typedef int (*fn_t)(void);

/* mov $v, %eax; ret */
static void emit(unsigned char *w, int v) {
    w[0] = 0xB8;
    memcpy(w + 1, &v, 4);
    w[5] = 0xC3;
}

static void doublemap(void) {
    int fd = memfd_create("rtmemory-jit", MFD_CLOEXEC);
    if (fd < 0 || ftruncate(fd, 4096)) fail("doublemap: memfd");
    unsigned char *w = mmap(0, 4096, PROT_READ | PROT_WRITE, MAP_SHARED, fd, 0);
    unsigned char *x = mmap(0, 4096, PROT_READ | PROT_EXEC, MAP_SHARED, fd, 0);
    if (w == MAP_FAILED || x == MAP_FAILED || w == x) fail("doublemap: the two views");
    close(fd);
    if (membarrier(MB_REG_PRIVATE_SYNC)) fail("doublemap: REGISTER_PRIVATE_EXPEDITED_SYNC_CORE");
    for (int v = 41; v <= 43; v++) {
        emit(w, v);
        if (membarrier(MB_PRIVATE_SYNC)) fail("doublemap: PRIVATE_EXPEDITED_SYNC_CORE");
        if (((fn_t)x)() != v) fail("doublemap: the executable view runs what the writable one wrote");
    }
    if (mprotect(w, 4096, PROT_READ | PROT_WRITE | PROT_EXEC) == 0) {
        /* Linux takes it; Burrow's W^X refuses it (EACCES). Either way put it back. */
        mprotect(w, 4096, PROT_READ | PROT_WRITE);
    } else if (errno != EACCES) {
        fail("doublemap: mprotect RWX is EACCES under W^X");
    }
    munmap(w, 4096);
    munmap(x, 4096);
    printf("rtmemory: doublemap ok\n");
}

/* The asymmetric fence: two threads wait for the same round to start, then
 * each stores its flag and loads the other's; the fast side has only a
 * compiler barrier, the slow side membarrier (or, nobarrier, nothing). */
static volatile int fa, fb, r_fast, r_slow, round_go, done_fast, done_slow, rounds, with_barrier;

/* Spins until *v is k, yielding now and then (one CPU: hand over). */
static void wait_for(volatile int *v, int k) {
    for (int i = 0; __atomic_load_n(v, __ATOMIC_ACQUIRE) != k; i++)
        if (i % 256 == 255) sched_yield();
}

static void *fast_side(void *arg) {
    (void)arg;
    for (int k = 1; k <= rounds; k++) {
        wait_for(&round_go, k);
        fa = 1;
        __asm__ volatile("" ::: "memory"); /* no fence: the slow side's membarrier is it */
        r_fast = fb;
        __atomic_store_n(&done_fast, k, __ATOMIC_RELEASE);
    }
    return 0;
}

static void *slow_side(void *arg) {
    (void)arg;
    for (int k = 1; k <= rounds; k++) {
        wait_for(&round_go, k);
        fb = 1;
        if (with_barrier) {
            if (membarrier(MB_PRIVATE)) fail("barrier: PRIVATE_EXPEDITED");
        } else {
            __asm__ volatile("" ::: "memory");
        }
        r_slow = fa;
        __atomic_store_n(&done_slow, k, __ATOMIC_RELEASE);
    }
    return 0;
}

static void barrier_case(int with) {
    if (with && membarrier(MB_REG_PRIVATE)) fail("barrier: REGISTER_PRIVATE_EXPEDITED");
    with_barrier = with;
    rounds = with ? BARRIER_ROUNDS : NOBARRIER_ROUNDS;
    pthread_t f, s;
    if (pthread_create(&f, 0, fast_side, 0) || pthread_create(&s, 0, slow_side, 0)) fail("barrier: threads");
    int misses = 0;
    for (int k = 1; k <= rounds; k++) {
        fa = fb = 0;
        __atomic_store_n(&round_go, k, __ATOMIC_RELEASE);
        wait_for(&done_fast, k);
        wait_for(&done_slow, k);
        if (r_slow == 0 && r_fast == 0) misses++;
    }
    pthread_join(f, 0);
    pthread_join(s, 0);
    if (!with) {
        printf("rtmemory: nobarrier %d misses in %d rounds\n", misses, rounds);
        return;
    }
    if (misses) {
        printf("rtmemory: FAIL barrier: %d rounds where both sides missed the other's store\n", misses);
        exit(1);
    }
    printf("rtmemory: barrier ok\n");
}

/* Safepoints: rt_poll reads the polling page; the handler holds the thread
 * until the page is readable, then resumes past the read. */
uint64_t rt_poll(volatile uint64_t *page);
extern char rt_poll_end[];
__asm__(".text\n.globl rt_poll\nrt_poll:\n  mov (%rdi), %rax\n.globl rt_poll_end\nrt_poll_end:\n  ret\n");

static volatile uint64_t *poll_page;
static volatile int armed_round, stopped, stopping, wrong;
static volatile int poll_quit;

static void at_safepoint(int sig, siginfo_t *si, void *ctx) {
    ucontext_t *uc = ctx;
    if (sig != SIGSEGV || si->si_addr != (void *)poll_page || si->si_code != SEGV_ACCERR ||
        uc->uc_mcontext.gregs[REG_RIP] != (greg_t)(uintptr_t)rt_poll) {
        wrong = 1;
    }
    int r = armed_round;
    __atomic_add_fetch(&stopped, 1, __ATOMIC_SEQ_CST);
    while (__atomic_load_n(&stopping, __ATOMIC_ACQUIRE) == r) sched_yield();
    uc->uc_mcontext.gregs[REG_RIP] = (greg_t)(uintptr_t)rt_poll_end;
}

static void *poller(void *arg) {
    (void)arg;
    while (!poll_quit) rt_poll(poll_page);
    return 0;
}

static void safepoint(void) {
    struct sigaction sa = {0};
    sa.sa_sigaction = at_safepoint;
    sa.sa_flags = SA_SIGINFO;
    sigaction(SIGSEGV, &sa, 0);
    poll_page = mmap(0, 4096, PROT_READ, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
    if (poll_page == MAP_FAILED) fail("safepoint: polling page");
    pthread_t t[POLL_THREADS];
    for (int i = 0; i < POLL_THREADS; i++)
        if (pthread_create(&t[i], 0, poller, 0)) fail("safepoint: thread");
    for (int r = 1; r <= POLL_ROUNDS; r++) {
        stopped = 0;
        armed_round = r;
        __atomic_store_n(&stopping, r, __ATOMIC_RELEASE);
        if (mprotect((void *)poll_page, 4096, PROT_NONE)) fail("safepoint: arm");
        while (__atomic_load_n(&stopped, __ATOMIC_ACQUIRE) < POLL_THREADS) sched_yield();
        if (mprotect((void *)poll_page, 4096, PROT_READ)) fail("safepoint: disarm");
        __atomic_store_n(&stopping, 0, __ATOMIC_RELEASE);
    }
    poll_quit = 1;
    for (int i = 0; i < POLL_THREADS; i++) pthread_join(t[i], 0);
    if (wrong) fail("safepoint: a stop's si_addr, si_code or RIP");
    signal(SIGSEGV, SIG_DFL);
    printf("rtmemory: safepoint ok\n");
}

int main(int argc, char **argv) {
    setvbuf(stdout, 0, _IOLBF, 0);
    if (argc > 1 && strcmp(argv[1], "nobarrier") == 0) {
        barrier_case(0);
        return 0;
    }
    long cmds = membarrier(MB_QUERY);
    if (cmds < 0 || !(cmds & MB_PRIVATE) || !(cmds & MB_PRIVATE_SYNC)) fail("membarrier QUERY lists the expedited commands");
    if (membarrier(MB_PRIVATE) != -1 || errno != EPERM) fail("membarrier PRIVATE_EXPEDITED unregistered is EPERM");
    reserve();
    doublemap();
    barrier_case(1);
    safepoint();
    printf("rtmemory: ok\n");
    return 0;
}
