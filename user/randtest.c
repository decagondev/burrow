/* randtest.c - the kernel's random bytes (W37-S01), on the host's Linux
 * and on Burrow alike: getrandom with each flag and a bad one, two reads
 * never equal, a forked child's bytes not its parent's, /dev/urandom and
 * /dev/random readable and /dev/random writable, AT_RANDOM different in a
 * program run again, and 1 MiB whose bytes and bits look uniform (a stuck
 * or broken generator fails, a good one passes; not a statistical
 * certificate). Prints "randtest: <check> ok" lines and "randtest: ok", or
 * "randtest: FAIL ..." and exits 1. Docs: docs/04-plan/waves/WAVE-37-audit.md. */
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/auxv.h>
#include <sys/random.h>
#include <sys/wait.h>
#include <unistd.h>

#define BIG_BYTES (1u << 20)

static int failed;
#define FAIL(...) do { printf("randtest: FAIL "); printf(__VA_ARGS__); printf("\n"); failed = 1; } while (0)
#define OK(name) printf("randtest: %s ok\n", name)

static int get(void *b, size_t n, unsigned flags) {
    return getrandom(b, n, flags) == (ssize_t)n;
}

static void flags(void) {
    uint8_t a[32], b[32];
    if (!get(a, sizeof a, 0) || !get(b, sizeof b, GRND_NONBLOCK) || memcmp(a, b, 32) == 0)
        FAIL("getrandom 0 / NONBLOCK");
    if (!get(a, sizeof a, GRND_RANDOM) || memcmp(a, b, 32) == 0) FAIL("getrandom RANDOM");
    if (getrandom(a, sizeof a, 0x80) != -1 || errno != EINVAL) FAIL("a bad flag not EINVAL");
    if (!failed) OK("getrandom flags");
}

static void forked(void) {
    uint8_t mine[32], theirs[32];
    int fd[2];
    if (pipe(fd) != 0) { FAIL("pipe"); return; }
    pid_t pid = fork();
    if (pid == 0) {
        uint8_t c[32];
        get(c, sizeof c, 0);
        write(fd[1], c, sizeof c);
        _exit(0);
    }
    get(mine, sizeof mine, 0);
    if (read(fd[0], theirs, sizeof theirs) != sizeof theirs) FAIL("the child's bytes");
    waitpid(pid, 0, 0);
    close(fd[0]);
    close(fd[1]);
    if (memcmp(mine, theirs, 32) == 0) FAIL("a child repeated its parent");
    else OK("fork");
}

static void devices(void) {
    uint8_t a[64], b[64];
    int u = open("/dev/urandom", O_RDONLY), r = open("/dev/random", O_RDWR);
    if (u < 0 || r < 0) { FAIL("open the devices"); return; }
    if (read(u, a, sizeof a) != sizeof a || read(r, b, sizeof b) != sizeof b || memcmp(a, b, 64) == 0)
        FAIL("device reads");
    if (write(r, "mix this in", 11) != 11) FAIL("a write to /dev/random");
    close(u);
    close(r);
    if (!failed) OK("devices");
}

/* AT_RANDOM in this run against the one in a run again ("again" prints it). */
static void at_random(const char *self) {
    int fd[2];
    if (pipe(fd) != 0) { FAIL("pipe"); return; }
    pid_t pid = fork();
    if (pid == 0) {
        dup2(fd[1], 1);
        execl(self, self, "again", (char *)0);
        _exit(127);
    }
    close(fd[1]);
    /* BUG-0130: musl's first fwrite to stdout writes up to a '\n' byte
     * before it learns the pipe is no terminal, so the 16 bytes can come
     * in two writes: read until all 16 or the end. */
    uint8_t other[16];
    ssize_t n = 0, got;
    while (n < 16 && (got = read(fd[0], other + n, sizeof other - n)) > 0) n += got;
    waitpid(pid, 0, 0);
    close(fd[0]);
    const uint8_t *mine = (const uint8_t *)getauxval(AT_RANDOM);
    if (!mine || n != 16) FAIL("AT_RANDOM (%zd bytes from the second run)", n);
    else if (memcmp(mine, other, 16) == 0) FAIL("AT_RANDOM repeated");
    else OK("AT_RANDOM");
}

/* Every byte value near 4096 times in 1 MiB, and every bit set near half the time. */
static void looks_uniform(void) {
    uint8_t *b = malloc(BIG_BYTES);
    static unsigned count[256], bit[8];
    size_t got = 0;
    while (got < BIG_BYTES) {
        ssize_t n = getrandom(b + got, BIG_BYTES - got, 0);
        if (n <= 0) { FAIL("a big read"); free(b); return; }
        got += (size_t)n;
    }
    for (size_t i = 0; i < BIG_BYTES; i++) {
        count[b[i]]++;
        for (int k = 0; k < 8; k++) bit[k] += b[i] >> k & 1;
    }
    free(b);
    for (int v = 0; v < 256; v++)
        if (count[v] < 3600 || count[v] > 4600) { FAIL("byte %#x %u times in 1 MiB", v, count[v]); return; }
    for (int k = 0; k < 8; k++)
        if (bit[k] < BIG_BYTES / 2 - 4000 || bit[k] > BIG_BYTES / 2 + 4000) { FAIL("bit %d set %u times", k, bit[k]); return; }
    OK("1 MiB looks uniform");
}

int main(int argc, char **argv) {
    if (argc > 1 && strcmp(argv[1], "again") == 0) {
        fwrite((const void *)getauxval(AT_RANDOM), 1, 16, stdout);
        return 0;
    }
    setvbuf(stdout, 0, _IONBF, 0);
    flags();
    forked();
    devices();
    at_random(argv[0][0] == '/' ? argv[0] : "/proc/self/exe");
    looks_uniform();
    if (failed) return 1;
    printf("randtest: ok\n");
    return 0;
}
