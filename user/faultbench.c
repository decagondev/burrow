/* faultbench.c - what a page fault costs (W36-S01, BUG-0104): fresh
 * anonymous pages touched for writing and for reading, fresh and reused
 * 1 MiB buffers filled, and copy-on-write breaks in a forked child, each
 * the median of several batches: "fault: <name> <value> us" (a page) or
 * "fault: <name> <value> MiB/s". Runs the same on the host's Linux and on
 * Burrow (make fault-bench). When /dev/lattrace exists (Burrow), it also
 * traces the first touches' faults and prints the nucleus's steps of them:
 * "fault: step <name> <us> us", "fault: trace <line>". Never changes
 * anything but its own memory. Docs: docs/04-plan/waves/WAVE-36-bare-metal-speed.md. */
#include <fcntl.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/wait.h>
#include <time.h>
#include <unistd.h>

#define BATCHES     7
#define PAGE_BYTES  4096
#define BUF_BYTES   (1u << 20)              /* one buffer: 256 pages */
#define BUFS        16                      /* per batch: 16 MiB of fresh pages */
#define COW_BYTES   (8u << 20)              /* written by the child after a fork */
#define TRACED_BUFS 8                       /* 2048 first touches traced */
#define FAULT_NR    4294901774ull           /* UREQ_FAULT | 14, a page fault's request */

static double now_us(void) {
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return ts.tv_sec * 1e6 + ts.tv_nsec / 1e3;
}

static int cmp(const void *a, const void *b) {
    double x = *(const double *)a, y = *(const double *)b;
    return (x > y) - (x < y);
}

static double median(double *t) {
    qsort(t, BATCHES, sizeof t[0], cmp);
    return t[BATCHES / 2];
}

static char *fresh(size_t n) {
    char *p = mmap(0, n, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
    if (p == MAP_FAILED) { perror("faultbench: mmap"); exit(1); }
    return p;
}

static volatile unsigned sink;

/* One batch of BUFS fresh buffers, each page touched once (a write, or a
 * read), in microseconds a page. */
static double touch_batch(int write) {
    char *b[BUFS];
    for (int i = 0; i < BUFS; i++) b[i] = fresh(BUF_BYTES);
    double t0 = now_us();
    for (int i = 0; i < BUFS; i++) {
        for (size_t off = 0; off < BUF_BYTES; off += PAGE_BYTES) {
            if (write) b[i][off] = 1;
            else sink += (unsigned char)b[i][off];
        }
    }
    double us = now_us() - t0;
    for (int i = 0; i < BUFS; i++) munmap(b[i], BUF_BYTES);
    return us / (BUFS * (BUF_BYTES / PAGE_BYTES));
}

static double touch(int write) {
    double t[BATCHES];
    for (int i = 0; i < BATCHES; i++) t[i] = touch_batch(write);
    return median(t);
}

/* BUFS 1 MiB fills, each into a fresh buffer or into the same one, in MiB/s. */
static double fill(int reuse) {
    double t[BATCHES];
    char *same = fresh(BUF_BYTES);
    memset(same, 0, BUF_BYTES);
    for (int i = 0; i < BATCHES; i++) {
        double t0 = now_us();
        for (int j = 0; j < BUFS; j++) {
            char *p = reuse ? same : fresh(BUF_BYTES);
            memset(p, j + 1, BUF_BYTES);
            if (!reuse) munmap(p, BUF_BYTES);
        }
        t[i] = BUFS / ((now_us() - t0) / 1e6);   /* MiB a second */
    }
    munmap(same, BUF_BYTES);
    return median(t);
}

/* One fork after COW_BYTES are written; the child writes every page again
 * and reports, through a pipe, its microseconds a page. */
static double cow_batch(char *mem) {
    int fds[2];
    if (pipe(fds) < 0) { perror("faultbench: pipe"); exit(1); }
    pid_t pid = fork();
    if (pid < 0) { perror("faultbench: fork"); exit(1); }
    if (pid == 0) {
        double t0 = now_us();
        for (size_t off = 0; off < COW_BYTES; off += PAGE_BYTES) mem[off] = 2;
        double us = (now_us() - t0) / (COW_BYTES / PAGE_BYTES);
        if (write(fds[1], &us, sizeof us) != sizeof us) _exit(1);
        _exit(0);
    }
    close(fds[1]);
    double us = -1;
    if (read(fds[0], &us, sizeof us) != sizeof us) us = -1;
    close(fds[0]);
    int st;
    waitpid(pid, &st, 0);
    if (us < 0 || !WIFEXITED(st) || WEXITSTATUS(st) != 0) { fprintf(stderr, "faultbench: child failed\n"); exit(1); }
    return us;
}

static double cow(void) {
    char *mem = fresh(COW_BYTES);
    memset(mem, 1, COW_BYTES);
    double t[BATCHES];
    for (int i = 0; i < BATCHES; i++) t[i] = cow_batch(mem);
    munmap(mem, COW_BYTES);
    return median(t);
}

/* The nucleus's steps of TRACED_BUFS buffers' first touches (Burrow only). */
static void trace(void) {
    int fd = open("/dev/lattrace", O_RDWR);
    if (fd < 0) return;
    char word[24], buf[512];
    snprintf(word, sizeof word, "%llu\n", FAULT_NR);
    if (write(fd, word, strlen(word)) < 0) { close(fd); return; }
    char *b[TRACED_BUFS];
    for (int i = 0; i < TRACED_BUFS; i++) b[i] = fresh(BUF_BYTES);
    for (int i = 0; i < TRACED_BUFS; i++)
        for (size_t off = 0; off < BUF_BYTES; off += PAGE_BYTES) b[i][off] = 1;
    close(fd);
    fd = open("/dev/lattrace", O_RDWR);
    ssize_t n = fd < 0 ? -1 : read(fd, buf, sizeof buf - 1);
    if (fd >= 0) { if (write(fd, "off\n", 4) < 0) perror("faultbench: off"); close(fd); }
    for (int i = 0; i < TRACED_BUFS; i++) munmap(b[i], BUF_BYTES);
    if (n <= 0) return;
    buf[n] = 0;
    for (char *line = strtok(buf, "\n"); line; line = strtok(0, "\n")) {
        char name[32]; double us;
        size_t len = strlen(line);
        int is_step = len > 3 && strcmp(line + len - 3, " us") == 0;
        if (is_step && sscanf(line, "%31s %lf us", name, &us) == 2 && strchr(name, '-'))
            printf("fault: step %s %.2f us\n", name, us);
        else printf("fault: trace %s\n", line);
    }
}

int main(void) {
    setvbuf(stdout, 0, _IOLBF, 0);
    printf("fault: median of %d batches, %d MiB each\n", BATCHES, BUFS);
    printf("fault: first-write %.2f us\n", touch(1));
    printf("fault: first-read %.2f us\n", touch(0));
    printf("fault: cow-write %.2f us\n", cow());
    printf("fault: fresh-fill %.0f MiB/s\n", fill(0));
    printf("fault: reused-fill %.0f MiB/s\n", fill(1));
    trace();
    printf("fault: ok\n");
    return 0;
}
