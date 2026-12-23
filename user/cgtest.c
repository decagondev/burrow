/* cgtest.c - cgroup v2's pids and memory controllers (W39-S04), as root,
 * under /sys/fs/cgroup/cgtest: a fork bomb held at pids.max (and
 * pids.events), a program allocating past memory.max killed alone with
 * oom_kill counted while a sibling group's process lives on, memory.current
 * back near its start once the hog is gone (PIT-164), cgroup.kill, a freeze
 * and a thaw, memory.current right after a program touched memory and a limit
 * set while one runs (W55-S02), "no internal processes" (for memory, a domain controller;
 * pids is threaded), /proc/self/cgroup. Each case runs
 * in a child that moves itself into its group. Usage: cgtest (on Linux as
 * root; it makes and removes its own groups). Prints "cgtest: <case>
 * ok|FAIL", then "cgtest: ok" or "cgtest: FAIL". On the host's Linux and on
 * Burrow. Docs: docs/04-plan/waves/WAVE-39-jails.md (S04). */
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/stat.h>
#include <sys/wait.h>
#include <time.h>
#include <unistd.h>

#define CG "/sys/fs/cgroup/cgtest"

static int failures;

#define NEED(x) do { if (!(x)) { printf("cgtest: line %d: errno %d\n", __LINE__, errno); fflush(stdout); return 1; } } while (0)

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
    char *at = key ? strstr(b, key) : b;
    if (!at) return -1;
    return strtol(at + (key ? strlen(key) : 0), 0, 10);
}

static void nap(int ms) {
    struct timespec t = {ms / 1000, (ms % 1000) * 1000000L};
    nanosleep(&t, 0);
}

static int join(const char *group) {
    char path[256];
    snprintf(path, sizeof path, CG "/%s/cgroup.procs", group);
    return put(path, "0");
}

static int status(pid_t pid) {
    int st = 0;
    waitpid(pid, &st, 0);
    return st;
}

static int c_pids(void) {
    NEED(mkdir(CG "/p", 0755) == 0 && put(CG "/p/pids.max", "4") == 0);
    NEED(join("p") == 0);
    int made = 0, refused = 0;
    pid_t kids[16];
    for (int i = 0; i < 16; i++) {
        pid_t k = fork();
        if (k == 0) {
            pause();
            _exit(0);
        }
        if (k < 0) {
            refused += errno == EAGAIN;
            continue;
        }
        kids[made++] = k;
    }
    NEED(made == 3 && refused == 13); /* this process and three children */
    NEED(num(CG "/p/pids.current", 0) == 4);
    NEED(num(CG "/p/pids.events", "max ") >= 1);
    for (int i = 0; i < made; i++) {
        kill(kids[i], SIGKILL);
        status(kids[i]);
    }
    NEED(num(CG "/p/pids.current", 0) == 1);
    return 0;
}

static int hog(void) {
    for (size_t mb = 0; mb < 64; mb++) {
        char *m = mmap(0, 1 << 20, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
        if (m == MAP_FAILED) return 2;
        memset(m, 1, 1 << 20);
    }
    return 3; /* should have been killed */
}

static int c_memory(void) {
    NEED(mkdir(CG "/m", 0755) == 0 && mkdir(CG "/other", 0755) == 0);
    NEED(put(CG "/m/memory.max", "16M") == 0);
    put(CG "/m/memory.swap.max", "0"); /* a Linux host with swap would swap the hog out */
    pid_t other = fork();
    if (other == 0) {
        if (join("other") != 0) _exit(1);
        pause();
        _exit(0);
    }
    pid_t h = fork();
    if (h == 0) {
        if (join("m") != 0) _exit(1);
        _exit(hog());
    }
    int st = status(h);
    NEED(WIFSIGNALED(st) && WTERMSIG(st) == SIGKILL);
    NEED(num(CG "/m/memory.events", "oom_kill ") >= 1);
    NEED(num(CG "/m/memory.peak", 0) <= 16 << 20);
    for (int i = 0; i < 100 && num(CG "/m/memory.current", 0) > 1 << 20; i++) nap(10);
    NEED(num(CG "/m/memory.current", 0) <= 1 << 20); /* given back (PIT-164) */
    NEED(kill(other, 0) == 0);                       /* the sibling lives */
    kill(other, SIGKILL);
    status(other);
    return 0;
}

static int c_kill(void) {
    NEED(mkdir(CG "/k", 0755) == 0);
    pid_t a = fork();
    if (a == 0) {
        if (join("k") != 0) _exit(1);
        if (fork() == 0) pause();
        pause();
        _exit(0);
    }
    for (int i = 0; i < 100 && num(CG "/k/pids.current", 0) < 2; i++) nap(10);
    NEED(put(CG "/k/cgroup.kill", "1") == 0);
    int st = status(a);
    NEED(WIFSIGNALED(st) && WTERMSIG(st) == SIGKILL);
    for (int i = 0; i < 100 && num(CG "/k/cgroup.events", "populated ") != 0; i++) nap(10);
    NEED(num(CG "/k/cgroup.events", "populated ") == 0);
    return 0;
}

static int c_freeze(void) {
    NEED(mkdir(CG "/f", 0755) == 0);
    int fds[2];
    NEED(pipe(fds) == 0);
    pid_t a = fork();
    if (a == 0) {
        if (join("f") != 0) _exit(1);
        for (;;) {
            write(fds[1], "t", 1);
            nap(5);
        }
    }
    char b[256];
    NEED(read(fds[0], b, 1) == 1);
    NEED(put(CG "/f/cgroup.freeze", "1") == 0);
    for (int i = 0; i < 100 && num(CG "/f/cgroup.events", "frozen ") != 1; i++) nap(10);
    NEED(num(CG "/f/cgroup.events", "frozen ") == 1);
    nap(50);
    fcntl(fds[0], F_SETFL, O_NONBLOCK);
    while (read(fds[0], b, sizeof b) > 0) /* what came before the freeze */
        ;
    nap(100);
    NEED(read(fds[0], b, sizeof b) < 0 && errno == EAGAIN); /* nothing while frozen */
    NEED(put(CG "/f/cgroup.freeze", "0") == 0);
    nap(100);
    NEED(read(fds[0], b, sizeof b) > 0); /* thawed: it writes again */
    kill(a, SIGKILL);
    status(a);
    return 0;
}

static int c_internal(void) {
    char line[256] = {0};
    NEED(mkdir(CG "/i", 0755) == 0 && mkdir(CG "/i/x", 0755) == 0);
    NEED(join("i") == 0);
    NEED(put(CG "/i/cgroup.subtree_control", "+memory") != 0 && errno == EBUSY); /* a domain controller */
    NEED(put(CG "/i/cgroup.subtree_control", "+pids") == 0);                       /* a threaded one may */
    int fd = open("/proc/self/cgroup", O_RDONLY);
    NEED(fd >= 0 && read(fd, line, sizeof line - 1) > 0);
    NEED(strcmp(line, "0::/cgtest/i\n") == 0);
    return 0;
}

static void run(const char *name, int (*fn)(void)) {
    fflush(stdout);
    pid_t pid = fork();
    if (pid == 0) _exit(fn());
    int st = status(pid);
    int ok = WIFEXITED(st) && WEXITSTATUS(st) == 0;
    printf("cgtest: %s %s\n", name, ok ? "ok" : "FAIL");
    failures += !ok;
}

static void cleanup(void) {
    const char *g[] = {"p", "m", "other", "k", "f", "i/x", "i", "c", "l"};
    for (size_t i = 0; i < sizeof g / sizeof g[0]; i++) {
        char path[256];
        snprintf(path, sizeof path, CG "/%s", g[i]);
        rmdir(path);
    }
    rmdir(CG);
}

/* A child in group g touches mb MiB, says so on the pipe, then waits for a
 * byte and touches another more MiB. */
static pid_t toucher(const char *g, int mb, int more, int said[2], int go[2]) {
    if (pipe(said) != 0 || pipe(go) != 0) return -1;
    pid_t pid = fork();
    if (pid != 0) return pid;
    char c = 0;
    if (join(g) != 0) _exit(1);
    for (int k = 0; k < 2; k++) {
        size_t n = (size_t)(k ? more : mb) << 20;
        char *m = mmap(0, n + 4096, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
        if (m == MAP_FAILED) _exit(2);
        for (size_t at = 0; at < n; at += 4096) m[at] = 1;
        write(said[1], &c, 1);
        if (read(go[0], &c, 1) != 1) _exit(3);
    }
    _exit(0);
}

/* What a program without a limit has touched is counted when asked. */
static int c_charged(void) {
    int said[2], go[2];
    char c = 0;
    NEED(mkdir(CG "/c", 0755) == 0);
    pid_t pid = toucher("c", 3, 1, said, go);
    NEED(pid > 0 && read(said[0], &c, 1) == 1);
    long at3 = num(CG "/c/memory.current", 0);
    NEED(at3 >= 3 << 20);
    NEED(write(go[1], &c, 1) == 1 && read(said[0], &c, 1) == 1);
    NEED(num(CG "/c/memory.current", 0) >= 4 << 20 && num(CG "/c/memory.peak", 0) >= 4 << 20);
    NEED(write(go[1], &c, 1) == 1 && status(pid) == 0);
    return 0;
}

/* A limit set while the program runs holds for its next touches. */
static int c_late_limit(void) {
    int said[2], go[2];
    char c = 0;
    NEED(mkdir(CG "/l", 0755) == 0);
    pid_t pid = toucher("l", 2, 32, said, go);
    NEED(pid > 0 && read(said[0], &c, 1) == 1);
    put(CG "/l/memory.swap.max", "0");
    NEED(put(CG "/l/memory.max", "8M") == 0);
    NEED(write(go[1], &c, 1) == 1);
    int st = status(pid);
    NEED(WIFSIGNALED(st) && WTERMSIG(st) == SIGKILL);
    NEED(num(CG "/l/memory.events", "oom_kill ") >= 1 && num(CG "/l/memory.peak", 0) <= 8 << 20);
    return 0;
}

int main(void) {
    cleanup();
    if (mkdir(CG, 0755) != 0 || put("/sys/fs/cgroup/cgroup.subtree_control", "+pids +memory") != 0 ||
        put(CG "/cgroup.subtree_control", "+pids +memory") != 0) {
        printf("cgtest: setup FAIL (errno %d)\n", errno);
        return 1;
    }
    run("pids", c_pids);
    run("memory", c_memory);
    run("kill", c_kill);
    run("freeze", c_freeze);
    run("internal", c_internal);
    run("charged", c_charged);
    run("late-limit", c_late_limit);
    cleanup();
    printf("cgtest: %s\n", failures ? "FAIL" : "ok");
    return failures != 0;
}
