/* touchtest.c - first touches of anonymous memory beside everything that
 * changes it (W55-S02): the nucleus fills them without asking the Go
 * kernel, so what must stay true is checked from outside. A page reads as
 * zeros the first time and keeps what is written; beside other threads'
 * mmap and munmap no page is another mapping's; mprotect, PROT_NONE and
 * MADV_DONTNEED hold for pages not touched yet; fork's child has the
 * parent's pages and not its later ones; mincore names touched pages only;
 * resident memory counts them. Usage: touchtest. Prints "touchtest: <case>
 * ok|FAIL", then "touchtest: ok" or "touchtest: FAIL". Run on the host's
 * Linux and on Burrow. Docs: docs/04-plan/waves/WAVE-55-fewer-requests.md. */
#define _GNU_SOURCE
#include <errno.h>
#include <pthread.h>
#include <setjmp.h>
#include <signal.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/wait.h>
#include <unistd.h>

#define PAGE     4096
#define THREADS  4

static int failures;

#define NEED(x) do { if (!(x)) { printf("touchtest: line %d: errno %d\n", __LINE__, errno); fflush(stdout); return 1; } } while (0)

/* pages of fresh memory; a Linux host's huge pages would fill 512 at once. */
static uint8_t *fresh(size_t pages) {
    uint8_t *m = mmap(0, pages * PAGE, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
    if (m == MAP_FAILED) return 0;
    madvise(m, pages * PAGE, MADV_NOHUGEPAGE);
    return m;
}

static int all_zero(const uint8_t *p) {
    static const uint8_t zero[PAGE];
    return memcmp(p, zero, PAGE) == 0;
}

/* 1 if the access faults. */
static sigjmp_buf back;
static void on_segv(int sig) { siglongjmp(back, sig); }
static int faults(volatile uint8_t *p, int write) {
    if (sigsetjmp(back, 1)) return 1;
    if (write) *p = 1; else (void)*p;
    return 0;
}

struct job { uint8_t *m; size_t pages; int id; int bad; pthread_barrier_t *start; };

static int start(void *(*fn)(void *), struct job *j) {
    pthread_t t[THREADS];
    pthread_barrier_t b;
    pthread_barrier_init(&b, 0, THREADS);
    for (int i = 0; i < THREADS; i++) {
        j[i].id = i;
        j[i].start = &b;
        if (pthread_create(&t[i], 0, fn, &j[i]) != 0) return 1;
    }
    int bad = 0;
    for (int i = 0; i < THREADS; i++) {
        pthread_join(t[i], 0);
        bad += j[i].bad;
    }
    return bad;
}

/* Every thread touches every page of one mapping, its own word in each. */
static void *share_pages(void *arg) {
    struct job *j = arg;
    pthread_barrier_wait(j->start);
    for (size_t i = 0; i < j->pages; i++) {
        volatile uint64_t *w = (uint64_t *)(j->m + i * PAGE) + j->id;
        if (*w != 0) j->bad++;
        *w = i * THREADS + j->id + 1;
    }
    return 0;
}

static int c_together(void) {
    enum { PAGES = 2000 };
    for (int round = 0; round < 8; round++) {
        uint8_t *m = fresh(PAGES);
        NEED(m);
        struct job j[THREADS] = {0};
        for (int i = 0; i < THREADS; i++) j[i] = (struct job){ .m = m, .pages = PAGES };
        NEED(start(share_pages, j) == 0);
        for (size_t i = 0; i < PAGES; i++)
            for (int t = 0; t < THREADS; t++) NEED(((uint64_t *)(m + i * PAGE))[t] == i * THREADS + t + 1);
        munmap(m, PAGES * PAGE);
    }
    return 0;
}

/* Each thread maps, fills and unmaps, so addresses and frames go round. */
static void *churn(void *arg) {
    struct job *j = arg;
    unsigned seed = j->id;
    pthread_barrier_wait(j->start);
    for (int round = 0; round < 1500; round++) {
        size_t n = 1 + rand_r(&seed) % 48;
        uint8_t *m = fresh(n);
        if (!m) { j->bad++; return 0; }
        for (size_t i = 0; i < n; i++) {
            size_t at = round % 2 ? n - 1 - i : i;
            if (!all_zero(m + at * PAGE)) j->bad++;
            memset(m + at * PAGE, j->id + 1, PAGE);
        }
        size_t cut = n / 3;                       /* the middle goes first, then the rest */
        if (cut) munmap(m + cut * PAGE, cut * PAGE);
        for (size_t i = 0; i < n; i++)
            if ((i < cut || i >= 2 * cut) && (m[i * PAGE] != j->id + 1 || m[i * PAGE + PAGE - 1] != j->id + 1)) j->bad++;
        munmap(m, (cut ? cut : n) * PAGE);        /* not the middle: another thread has it now */
        if (cut) munmap(m + 2 * cut * PAGE, (n - 2 * cut) * PAGE);
    }
    return 0;
}

static int c_churn(void) {
    struct job j[THREADS] = {0};
    NEED(start(churn, j) == 0);
    return 0;
}

static int c_protect(void) {
    uint8_t *m = fresh(64);
    NEED(m);
    m[0] = 7;
    NEED(mprotect(m, 32 * PAGE, PROT_READ) == 0);
    NEED(!faults(m + 5 * PAGE, 0) && m[5 * PAGE] == 0);
    NEED(faults(m + 6 * PAGE, 1) && faults(m, 1) && m[0] == 7);
    NEED(mprotect(m, 16 * PAGE, PROT_NONE) == 0);
    NEED(faults(m, 0) && faults(m + 9 * PAGE, 0) && faults(m + 9 * PAGE, 1));
    NEED(!faults(m + 40 * PAGE, 1));
    NEED(mprotect(m, 32 * PAGE, PROT_READ | PROT_WRITE) == 0);
    NEED(m[0] == 7 && !faults(m + 9 * PAGE, 1) && !faults(m + 6 * PAGE, 1));
    munmap(m + 48 * PAGE, 8 * PAGE);
    NEED(!faults(m + 47 * PAGE, 1) && faults(m + 48 * PAGE, 0) && faults(m + 55 * PAGE, 1) && !faults(m + 56 * PAGE, 1));
    munmap(m, 64 * PAGE);
    return 0;
}

static int c_dontneed(void) {
    uint8_t *m = fresh(64);
    NEED(m);
    for (int round = 0; round < 20; round++) {
        for (int i = 0; i < 64; i++) {
            NEED(all_zero(m + i * PAGE));
            memset(m + i * PAGE, 0xA5, PAGE);
        }
        NEED(madvise(m, 64 * PAGE, MADV_DONTNEED) == 0);
    }
    munmap(m, 64 * PAGE);
    return 0;
}

/* Threads fill a mapping while the main thread forks: a child sees each
 * page zero or filled, writes its own, and the parent never sees that. */
static void *fill_slowly(void *arg) {
    struct job *j = arg;
    pthread_barrier_wait(j->start);
    for (size_t i = j->id; i < j->pages; i += THREADS) {
        memset(j->m + i * PAGE, 0x11, PAGE);
        if (i % 64 < THREADS) usleep(200);
    }
    return 0;
}

static int child_checks(uint8_t *m, size_t pages) {
    for (size_t i = 0; i < pages; i++) {
        uint8_t *p = m + i * PAGE;
        if (p[0] != 0 && p[0] != 0x11) return 1;
        p[1] = 0x22;
        if (p[1] != 0x22) return 2;
    }
    return 0;
}

static void *fork_all(void *arg) {
    struct job *j = arg;
    if (j->id != 0) return fill_slowly(arg);
    pthread_barrier_wait(j->start);
    for (int k = 0; k < 12; k++) {
        pid_t pid = fork();
        if (pid == 0) _exit(child_checks(j->m, j->pages));
        int st = -1;
        if (pid < 0 || waitpid(pid, &st, 0) != pid || st != 0) j->bad++;
    }
    return 0;
}

static int c_fork(void) {
    enum { PAGES = 4096 };
    uint8_t *m = fresh(PAGES);
    NEED(m);
    struct job j[THREADS] = {0};
    for (int i = 0; i < THREADS; i++) j[i] = (struct job){ .m = m, .pages = PAGES };
    NEED(start(fork_all, j) == 0);
    for (size_t i = 0; i < PAGES; i++) {
        uint8_t want = i % THREADS ? 0x11 : 0;       /* thread 0 forked instead */
        NEED(m[i * PAGE] == want && m[i * PAGE + 1] == want);
    }
    munmap(m, PAGES * PAGE);
    return 0;
}

static int c_mincore(void) {
    unsigned char in[64];
    uint8_t *m = fresh(64);
    NEED(m);
    m[10 * PAGE] = 1;
    m[30 * PAGE] = 1;
    NEED(mincore(m, 64 * PAGE, in) == 0);
    for (int i = 0; i < 64; i++) NEED((in[i] & 1) == (i == 10 || i == 30));
    munmap(m, 64 * PAGE);
    return 0;
}

static long resident(void) {
    long size = 0, rss = 0;
    FILE *f = fopen("/proc/self/statm", "r");
    if (!f) return -1;
    if (fscanf(f, "%ld %ld", &size, &rss) != 2) rss = -1;
    fclose(f);
    return rss;
}

static int c_resident(void) {
    long before = resident();
    uint8_t *m = fresh(1000);
    NEED(m && before > 0);
    for (int i = 0; i < 1000; i++) m[i * PAGE] = 1;
    long after = resident();
    NEED(after - before >= 950 && after - before <= 1100);   /* Linux counts in batches a thread */
    munmap(m, 1000 * PAGE);
    NEED(resident() < before + 100);
    return 0;
}

static void run(const char *name, int (*fn)(void)) {
    int bad = fn();
    failures += bad;
    printf("touchtest: %s %s\n", name, bad ? "FAIL" : "ok");
    fflush(stdout);
}

int main(void) {
    signal(SIGSEGV, on_segv);
    run("together", c_together);
    run("churn", c_churn);
    run("protect", c_protect);
    run("dontneed", c_dontneed);
    run("fork", c_fork);
    run("mincore", c_mincore);
    run("resident", c_resident);
    printf("touchtest: %s\n", failures ? "FAIL" : "ok");
    return failures != 0;
}
