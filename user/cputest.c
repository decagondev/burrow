/* cputest.c - cgroup v2's cpu controller (W39-S05), as root, under
 * /sys/fs/cgroup/cputest: groups of cpu.weight 100 and 300, each with a
 * spinner for every CPU online (twice the machine's worth, so they must
 * share; Burrow keeps affinity masks without applying them), share the CPUs
 * about 1:3; a spinner under cpu.max "25000 100000"
 * gets about a quarter of a CPU and cpu.stat counts its throttled periods;
 * cpu.weight and cpu.max refuse what Linux refuses. Shares are CPU time
 * over a second, read from /proc/<pid>/stat. Usage: cputest (on Linux as
 * root). Prints "cputest: <case> ok|FAIL", then "cputest: ok" or "cputest:
 * FAIL". On the host's Linux and on Burrow.
 * Docs: docs/04-plan/waves/WAVE-39-jails.md (S05). */
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <sys/wait.h>
#include <time.h>
#include <unistd.h>

#define CG "/sys/fs/cgroup/cputest"

static int failures;

#define NEED(x) do { if (!(x)) { printf("cputest: line %d: errno %d\n", __LINE__, errno); fflush(stdout); return 1; } } while (0)

static int put(const char *path, const char *text) {
    int fd = open(path, O_WRONLY);
    if (fd < 0) return -1;
    int n = write(fd, text, strlen(text));
    close(fd);
    return n == (int)strlen(text) ? 0 : -1;
}

static long num(const char *path, const char *key) {
    char b[1024] = {0};
    int fd = open(path, O_RDONLY);
    if (fd < 0) return -1;
    read(fd, b, sizeof b - 1);
    close(fd);
    char *at = strstr(b, key);
    return at ? strtol(at + strlen(key), 0, 10) : -1;
}

/* ticks is a process's utime + stime from /proc/<pid>/stat. */
static long ticks(pid_t pid) {
    char path[64], b[1024] = {0};
    snprintf(path, sizeof path, "/proc/%d/stat", pid);
    int fd = open(path, O_RDONLY);
    if (fd < 0) return -1;
    read(fd, b, sizeof b - 1);
    close(fd);
    char *p = strrchr(b, ')');
    long u = 0, s = 0;
    if (!p || sscanf(p + 2, "%*c %*d %*d %*d %*d %*d %*u %*u %*u %*u %*u %ld %ld", &u, &s) != 2) return -1;
    return u + s;
}

static void nap(int ms) {
    struct timespec t = {ms / 1000, (ms % 1000) * 1000000L};
    nanosleep(&t, 0);
}

/* spin starts a spinner in group (a path under CG). */
static pid_t spin(const char *group) {
    pid_t pid = fork();
    if (pid == 0) {
        char path[256];
        snprintf(path, sizeof path, CG "/%s/cgroup.procs", group);
        if (put(path, "0") != 0) _exit(1);
        for (volatile unsigned long i = 0;; i++)
            ;
    }
    return pid;
}

static void stop(pid_t pid) {
    kill(pid, SIGKILL);
    waitpid(pid, 0, 0);
}

static int c_weights(void) {
    NEED(mkdir(CG "/light", 0755) == 0 && mkdir(CG "/heavy", 0755) == 0);
    NEED(put(CG "/light/cpu.weight", "100") == 0 && put(CG "/heavy/cpu.weight", "300") == 0);
    long n = sysconf(_SC_NPROCESSORS_ONLN);
    if (n < 1 || n > 64) n = 1;
    pid_t a[64], b[64];
    for (long i = 0; i < n; i++) {
        a[i] = spin("light");
        b[i] = spin("heavy");
    }
    nap(300); /* all placed */
    long a0 = 0, b0 = 0, da = 0, db = 0;
    for (long i = 0; i < n; i++) {
        a0 += ticks(a[i]);
        b0 += ticks(b[i]);
    }
    nap(1500);
    for (long i = 0; i < n; i++) {
        da += ticks(a[i]);
        db += ticks(b[i]);
    }
    da -= a0;
    db -= b0;
    for (long i = 0; i < n; i++) {
        stop(a[i]);
        stop(b[i]);
    }
    printf("cputest: weights %ld : %ld ticks\n", da, db);
    NEED(da > 0 && db >= 2 * da && db <= 4 * da); /* 1:3 */
    return 0;
}

static int c_max(void) {
    NEED(mkdir(CG "/quarter", 0755) == 0 && put(CG "/quarter/cpu.max", "25000 100000") == 0);
    pid_t a = spin("quarter");
    nap(300);
    long a0 = ticks(a);
    struct timespec t0, t1;
    clock_gettime(CLOCK_MONOTONIC, &t0);
    nap(1500);
    clock_gettime(CLOCK_MONOTONIC, &t1);
    long da = ticks(a) - a0, hz = sysconf(_SC_CLK_TCK);
    long wall = (t1.tv_sec - t0.tv_sec) * hz + (t1.tv_nsec - t0.tv_nsec) * hz / 1000000000L;
    stop(a);
    printf("cputest: max %ld of %ld ticks\n", da, wall);
    NEED(da * 100 >= 15 * wall && da * 100 <= 35 * wall); /* a quarter */
    NEED(num(CG "/quarter/cpu.stat", "nr_throttled ") >= 5);
    return 0;
}

static int c_refusals(void) {
    NEED(mkdir(CG "/r", 0755) == 0);
    NEED(put(CG "/r/cpu.weight", "0") != 0 && errno == ERANGE);
    NEED(put(CG "/r/cpu.weight", "10001") != 0 && errno == ERANGE);
    NEED(put(CG "/r/cpu.max", "500 100000") != 0 && errno == EINVAL); /* a quota under 1 ms */
    NEED(put(CG "/r/cpu.max", "max 100000") == 0);
    NEED(num(CG "/r/cpu.max", "max ") == 100000);
    return 0;
}

static void run(const char *name, int (*fn)(void)) {
    fflush(stdout);
    pid_t pid = fork();
    if (pid == 0) _exit(fn());
    int st = 0;
    waitpid(pid, &st, 0);
    int ok = WIFEXITED(st) && WEXITSTATUS(st) == 0;
    printf("cputest: %s %s\n", name, ok ? "ok" : "FAIL");
    failures += !ok;
}

static void cleanup(void) {
    const char *g[] = {"light", "heavy", "quarter", "r"};
    for (size_t i = 0; i < sizeof g / sizeof g[0]; i++) {
        char path[256];
        snprintf(path, sizeof path, CG "/%s", g[i]);
        rmdir(path);
    }
    rmdir(CG);
}

int main(void) {
    cleanup();
    if (mkdir(CG, 0755) != 0 || put("/sys/fs/cgroup/cgroup.subtree_control", "+cpu") != 0 ||
        put(CG "/cgroup.subtree_control", "+cpu") != 0) {
        printf("cputest: setup FAIL (errno %d)\n", errno);
        return 1;
    }
    run("weights", c_weights);
    run("max", c_max);
    run("refusals", c_refusals);
    nap(100);
    cleanup();
    printf("cputest: %s\n", failures ? "FAIL" : "ok");
    return failures != 0;
}
