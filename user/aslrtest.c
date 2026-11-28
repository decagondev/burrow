/* aslrtest.c - address space layout randomization (W38-S05): runs itself
 * 64 times and reads where each run's stack, mmap area, heap, code (a
 * static PIE) and vDSO landed, then wants every region to differ between
 * runs, with at least as many random bits as Linux gives (counted as the
 * bits that ever differ from the first run), and the same layout twice
 * under personality(ADDR_NO_RANDOMIZE). Prints "aslrtest: <region> ok|FAIL
 * (<bits> bits)" lines and "aslrtest: ok" or "aslrtest: FAIL"; the same
 * on the host's Linux and on Burrow. Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S05). */
#define _GNU_SOURCE
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/auxv.h>
#include <sys/mman.h>
#include <sys/personality.h>
#include <sys/wait.h>
#include <unistd.h>

#define RUNS 64
enum { STACK, MMAP, HEAP, CODE, VDSO, NREG };
static const char *names[NREG] = {"stack", "mmap", "heap", "code", "vdso"};
static const int least[NREG] = {20, 24, 10, 24, 10}; /* Linux: 22, 28, 13, 28 bits, the vDSO near the stack */

static int report(void) {
    int here;
    void *m = mmap(0, 4096, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
    printf("%lx %lx %lx %lx %lx\n", (unsigned long)&here, (unsigned long)m, (unsigned long)sbrk(0),
           (unsigned long)&report, getauxval(AT_SYSINFO_EHDR));
    return 0;
}

/* once runs self --report and reads its five addresses. */
static int once(const char *self, unsigned long v[NREG]) {
    int fd[2];
    if (pipe(fd) != 0)
        return -1;
    pid_t pid = fork();
    if (pid == 0) {
        dup2(fd[1], 1);
        execl(self, self, "--report", (char *)0);
        _exit(127);
    }
    close(fd[1]);
    char buf[256];
    ssize_t n = 0, got;
    while (n < (ssize_t)sizeof buf - 1 && (got = read(fd[0], buf + n, sizeof buf - 1 - n)) > 0)
        n += got;
    buf[n > 0 ? n : 0] = 0;
    close(fd[0]);
    int st;
    waitpid(pid, &st, 0);
    return sscanf(buf, "%lx %lx %lx %lx %lx", &v[0], &v[1], &v[2], &v[3], &v[4]) == NREG ? 0 : -1;
}

int main(int argc, char **argv) {
    if (argc > 1 && strcmp(argv[1], "--report") == 0)
        return report();
    setvbuf(stdout, NULL, _IONBF, 0);
    char self[256];
    ssize_t n = readlink("/proc/self/exe", self, sizeof self - 1);
    self[n > 0 ? n : 0] = 0;
    unsigned long first[NREG], v[NREG], differ[NREG] = {0};
    int failures = 0;
    if (n <= 0 || once(self, first) != 0) {
        printf("aslrtest: setup FAIL\n");
        return 1;
    }
    for (int r = 1; r < RUNS; r++) {
        if (once(self, v) != 0) {
            printf("aslrtest: run %d FAIL\n", r);
            return 1;
        }
        for (int i = 0; i < NREG; i++)
            differ[i] |= v[i] ^ first[i];
    }
    for (int i = 0; i < NREG; i++) {
        int bits = __builtin_popcountl(differ[i]);
        int ok = bits >= least[i];
        printf("aslrtest: %s %s (%d bits)\n", names[i], ok ? "ok" : "FAIL", bits);
        failures += !ok;
    }
    unsigned long a[NREG], b[NREG];
    int same = personality(ADDR_NO_RANDOMIZE) != -1 && once(self, a) == 0 && once(self, b) == 0 &&
               memcmp(a, b, sizeof a) == 0;
    printf("aslrtest: norandomize %s\n", same ? "ok" : "FAIL");
    failures += !same;
    printf("aslrtest: %s\n", failures ? "FAIL" : "ok");
    return failures != 0;
}
