/* rtsystem.c - the system facts managed runtimes read at start, read the way
 * they read them (W44-S04; rtpatterns.c has S01's faults, rtmemory.c S03's
 * memory). cpus: /sys's online and possible, sysconf, the affinity mask,
 * /proc/stat, cpuinfo and node0's cpulist agree. caches: cpu0/cache/index*
 * (.NET's GC sizes from them), each size its geometry. getcpu: an online CPU,
 * node 0, the vDSO's answer where the thread stayed. sysconf: meminfo's.
 * proc: stat, cmdline, statm, a thread's name in task/<tid>/comm. cgroup:
 * /proc/self/cgroup and mountinfo lead to cpu.max and memory.max; as root a
 * cgroup is made, joined, read back, left. inet6: lo's ::1 in if_inet6.
 * signals: tgkill holds a thread spinning in user code in its handler 100
 * times (a runtime's suspension) and interrupts a read that restarts.
 * Prints "rtsystem: <case> ok" each, then "rtsystem: ok"; FAIL and exit 1
 * otherwise. Runs on Linux and Burrow (make ports-smoke); never leaves a
 * thread or a cgroup behind. Docs: WAVE-44-runtime-groundwork.md (S04). */
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <pthread.h>
#include <sched.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <net/if.h>
#include <time.h>
#include <unistd.h>

static char buf[65536];
static int ncpu;

static void fail(const char *what) {
    printf("rtsystem: FAIL %s\n", what);
    exit(1);
}

/* rd reads a whole file into buf, NUL-terminated; -1 when it cannot. */
static int rd(const char *path) {
    int fd = open(path, O_RDONLY | O_CLOEXEC), n = 0, r;
    if (fd < 0) return -1;
    while ((r = read(fd, buf + n, sizeof buf - 1 - n)) > 0) n += r;
    close(fd);
    buf[n] = 0;
    return r < 0 ? -1 : n;
}

static int wr(const char *path, const char *text) {
    int fd = open(path, O_WRONLY | O_CLOEXEC), r;
    if (fd < 0) return -1;
    r = write(fd, text, strlen(text));
    close(fd);
    return r == (int)strlen(text) ? 0 : -1;
}

/* count is how many CPUs a list like "0-3,6" names; has0 whether 0 is one. */
static int count(const char *s, int *has0) {
    int n = 0, a, b, used;
    if (has0) *has0 = 0;
    while (sscanf(s, "%d%n", &a, &used) == 1) {
        s += used, b = a;
        if (*s == '-' && sscanf(s + 1, "%d%n", &b, &used) == 1) s += used + 1;
        if (has0 && a == 0) *has0 = 1;
        n += b - a + 1;
        if (*s != ',') break;
        s++;
    }
    return n;
}

static int lines_starting(const char *prefix, int digit) {
    int n = 0;
    for (char *l = buf; l && *l; l = strchr(l, '\n'), l = l ? l + 1 : 0)
        if (strncmp(l, prefix, strlen(prefix)) == 0 && (!digit || (l[strlen(prefix)] >= '0' && l[strlen(prefix)] <= '9'))) n++;
    return n;
}

static void cpus(void) {
    char online[256];
    cpu_set_t set;
    if (rd("/sys/devices/system/cpu/online") < 0 || (ncpu = count(buf, 0)) < 1) fail("cpus: /sys/devices/system/cpu/online");
    snprintf(online, sizeof online, "%s", buf);
    if (rd("/sys/devices/system/cpu/possible") < 0 || count(buf, 0) < ncpu) fail("cpus: possible names every CPU online");
    if (sysconf(_SC_NPROCESSORS_ONLN) != ncpu) fail("cpus: sysconf(_SC_NPROCESSORS_ONLN) is online's count");
    if (sched_getaffinity(0, sizeof set, &set) || CPU_COUNT(&set) != ncpu) fail("cpus: the affinity mask has every CPU online");
    if (rd("/proc/stat") < 0 || lines_starting("cpu ", 0) != 1 || lines_starting("cpu", 1) != ncpu) fail("cpus: /proc/stat has a line per CPU");
    if (rd("/proc/cpuinfo") < 0 || lines_starting("processor", 0) != ncpu) fail("cpus: /proc/cpuinfo has a block per CPU");
    if (rd("/sys/devices/system/node/online") < 0 || buf[0] != '0') fail("cpus: node 0 online");
    if (rd("/sys/devices/system/node/node0/cpulist") < 0 || strcmp(buf, online)) fail("cpus: node0's cpulist is online's");
    for (int i = 0; i < ncpu; i++) {
        char p[64];
        snprintf(p, sizeof p, "/sys/devices/system/cpu/cpu%d", i);
        if (access(p, F_OK)) fail("cpus: a cpuN directory per CPU online");
    }
    printf("rtsystem: cpus ok\n");
}

static long cache_num(int i, const char *name) {
    char p[96];
    snprintf(p, sizeof p, "/sys/devices/system/cpu/cpu0/cache/index%d/%s", i, name);
    if (rd(p) < 0) fail("caches: a file of an index");
    return atol(buf);
}

static void caches(void) {
    int i, l1d = 0, has0;
    char p[96];
    for (i = 0;; i++) {
        snprintf(p, sizeof p, "/sys/devices/system/cpu/cpu0/cache/index%d/type", i);
        if (rd(p) < 0) break;
        int data = strcmp(buf, "Data\n") == 0;
        if (!data && strcmp(buf, "Instruction\n") && strcmp(buf, "Unified\n")) fail("caches: type is Data, Instruction or Unified");
        long level = cache_num(i, "level"), line = cache_num(i, "coherency_line_size");
        long size = cache_num(i, "size");
        if (buf[strlen(buf) - 2] != 'K' || size <= 0) fail("caches: size in K");
        if (level < 1 || level > 4 || line < 16 || (line & (line - 1))) fail("caches: level and line size");
        if (cache_num(i, "ways_of_associativity") * cache_num(i, "physical_line_partition") * line * cache_num(i, "number_of_sets") != size * 1024)
            fail("caches: size is ways x partitions x line x sets");
        snprintf(p, sizeof p, "/sys/devices/system/cpu/cpu0/cache/index%d/shared_cpu_list", i);
        if (rd(p) < 0 || count(buf, &has0) < 1 || !has0) fail("caches: cpu0 shares its own cache");
        l1d += data && level == 1;
    }
    if (i < 2 || !l1d) fail("caches: at least two, one a level-1 data cache");
    printf("rtsystem: caches ok\n");
}

static void getcpu_case(void) {
    unsigned c, node;
    int calls = 0, stayed = 0, agree = 0; /* a thread often wakes on another CPU after a call: judge those that stayed */
    for (; calls < 2000 || (stayed < 100 && calls < 100000); calls++) { /* on a busy host few stay */
        int before = sched_getcpu();
        if (syscall(SYS_getcpu, &c, &node, 0) || (int)c >= ncpu || node) fail("getcpu: an online CPU, node 0");
        if (sched_getcpu() == before) stayed++, agree += before == (int)c;
    }
    if (stayed < 100 || agree * 10 < stayed * 9) {
        printf("rtsystem: getcpu stayed %d of %d, agreed %d\n", stayed, calls, agree);
        fail("getcpu: the system call agrees with the vDSO");
    }
    if (syscall(SYS_getcpu, (void *)8, 0, 0) != -1 || errno != EFAULT) fail("getcpu: a bad pointer is EFAULT");
    printf("rtsystem: getcpu ok\n");
}

static void sysconf_case(void) {
    long total = 0, avail = -1;
    if (sysconf(_SC_PAGESIZE) != 4096 || sysconf(_SC_CLK_TCK) != 100) fail("sysconf: page size and clock ticks");
    if (rd("/proc/meminfo") < 0) fail("sysconf: /proc/meminfo");
    char *t = strstr(buf, "MemTotal:"), *a = strstr(buf, "MemAvailable:");
    if (t) total = atol(t + 9);
    if (a) avail = atol(a + 13);
    if (total <= 0 || avail < 0 || avail > total) fail("sysconf: MemTotal and MemAvailable");
    long phys_kb = sysconf(_SC_PHYS_PAGES) * 4;
    if (phys_kb < total * 99 / 100 || phys_kb > total * 101 / 100) fail("sysconf: _SC_PHYS_PAGES is MemTotal");
    printf("rtsystem: sysconf ok\n");
}

static volatile int named, namer_tid;
static void *namer(void *arg) {
    namer_tid = syscall(SYS_gettid);
    while (!named) sched_yield();
    return arg;
}

static void proc_case(int argc, char **argv) {
    pthread_t th;
    long size, res;
    char p[96];
    if (rd("/proc/self/stat") < 0 || !strstr(buf, " (rtsystem) ")) fail("proc: stat's comm");
    char *f = strrchr(buf, ')');
    int field = 2;
    for (; *f && field < 39; f++) field += *f == ' ';
    if (atoi(f) < 0 || atoi(f) >= ncpu) fail("proc: stat's processor is online");
    int n = rd("/proc/self/cmdline"), off = 0;
    for (int i = 0; i < argc; off += strlen(argv[i]) + 1, i++)
        if (off >= n || strcmp(buf + off, argv[i])) fail("proc: cmdline is argv");
    if (rd("/proc/self/statm") < 0 || sscanf(buf, "%ld %ld", &size, &res) != 2 || res > size || res < 0 || size <= 0) fail("proc: statm"); /* resident lags on Linux (per-thread counters) */
    if (pthread_create(&th, 0, namer, 0) || pthread_setname_np(th, "rt-worker")) fail("proc: a thread named");
    while (!namer_tid) sched_yield();
    snprintf(p, sizeof p, "/proc/self/task/%d/comm", namer_tid);
    if (rd(p) < 0 || strcmp(buf, "rt-worker\n")) fail("proc: task comm is the thread's name");
    named = 1;
    pthread_join(th, 0);
    printf("rtsystem: proc ok\n");
}

/* limits checks a cgroup directory's cpu.max and memory.max as the
 * runtimes parse them: "max" or a number, cpu.max's period after it. */
static void limits(const char *dir, const char *want_cpu, const char *want_mem) {
    char p[512], quota[32];
    long period;
    snprintf(p, sizeof p, "%s/cpu.max", dir);
    if (rd(p) < 0 || sscanf(buf, "%31s %ld", quota, &period) != 2 || period <= 0 ||
        (strcmp(quota, "max") && atol(quota) <= 0)) fail("cgroup: cpu.max is a quota and a period");
    if (want_cpu && strcmp(buf, want_cpu)) fail("cgroup: cpu.max reads back");
    snprintf(p, sizeof p, "%s/memory.max", dir);
    if (rd(p) < 0 || (strcmp(buf, "max\n") && atol(buf) <= 0)) fail("cgroup: memory.max is max or a size");
    if (want_mem && strcmp(buf, want_mem)) fail("cgroup: memory.max reads back");
}

static void cgroup_case(void) {
    char mnt[256] = "", path[256], dir[512], p[600], pid[32];
    if (rd("/proc/self/cgroup") < 0 || sscanf(buf, "0::%255s", path) != 1) fail("cgroup: /proc/self/cgroup is v2's 0::path");
    if (rd("/proc/self/mountinfo") < 0) fail("cgroup: mountinfo");
    for (char *l = buf; l && *l; l = strchr(l, '\n'), l = l ? l + 1 : 0) {
        char *dash = strstr(l, " - cgroup2 "), *nl = strchr(l, '\n');
        if (dash && (!nl || dash < nl) && sscanf(l, "%*s %*s %*s %*s %255s", mnt) == 1) break;
        mnt[0] = 0;
    }
    if (!mnt[0]) fail("cgroup: a cgroup2 mount in mountinfo");
    snprintf(dir, sizeof dir, "%s%s", mnt, strcmp(path, "/") ? path : "");
    snprintf(p, sizeof p, "%s/cgroup.controllers", dir);
    if (rd(p) < 0) fail("cgroup: the cgroup's cgroup.controllers");
    if (strcmp(path, "/") && strstr(buf, "cpu") && strstr(buf, "memory")) limits(dir, 0, 0);
    if (geteuid() == 0 && strcmp(path, "/") == 0) { /* Burrow's console: make one, join it, leave it */
        snprintf(dir, sizeof dir, "%s/rtsystem", mnt);
        snprintf(p, sizeof p, "%s/cgroup.subtree_control", mnt);
        if (mkdir(dir, 0755) || wr(p, "+cpu +memory")) fail("cgroup: a cgroup with cpu and memory");
        snprintf(p, sizeof p, "%s/cpu.max", dir);
        if (wr(p, "50000 100000")) fail("cgroup: cpu.max written");
        snprintf(p, sizeof p, "%s/memory.max", dir);
        if (wr(p, "268435456")) fail("cgroup: memory.max written");
        snprintf(pid, sizeof pid, "%d", getpid());
        snprintf(p, sizeof p, "%s/cgroup.procs", dir);
        if (wr(p, pid) || rd("/proc/self/cgroup") < 0 || strcmp(buf, "0::/rtsystem\n")) fail("cgroup: joined");
        limits(dir, "50000 100000\n", "268435456\n");
        snprintf(p, sizeof p, "%s/cgroup.procs", mnt);
        if (wr(p, pid) || rmdir(dir)) fail("cgroup: left and removed");
    }
    printf("rtsystem: cgroup ok\n");
}

static void inet6(void) {
    char want[64];
    snprintf(want, sizeof want, "00000000000000000000000000000001 %02x 80 10 80       lo\n", if_nametoindex("lo"));
    if (rd("/proc/net/if_inet6") < 0 || !strstr(buf, want)) fail("inet6: lo's ::1 in /proc/net/if_inet6");
    printf("rtsystem: inet6 ok\n");
}

static volatile int sus_in, sus_release, spin_quit, worker_tid, usr2_seen;
static volatile unsigned long spins;

/* a runtime's suspension: held in the handler until released */
static void on_suspend(int sig) { (void)sig; sus_in = 1; while (!sus_release) sched_yield(); sus_release = sus_in = 0; }
static void on_usr2(int sig) { (void)sig; usr2_seen++; }

static void *spinner(void *arg) { worker_tid = syscall(SYS_gettid); while (!spin_quit) spins++; return arg; }
static void *reader(void *arg) { char c; worker_tid = syscall(SYS_gettid); return (void *)(long)read(*(int *)arg, &c, 1); }
static void tg(int sig) { if (syscall(SYS_tgkill, getpid(), worker_tid, sig)) fail("signals: tgkill"); }

static void signals(void) {
    struct sigaction sa = {.sa_handler = on_suspend, .sa_flags = SA_RESTART};
    struct timespec ms = {0, 1000000};
    pthread_t th;
    int fds[2];
    void *got;
    sigaction(SIGUSR1, &sa, 0);
    sa.sa_handler = on_usr2;
    sigaction(SIGUSR2, &sa, 0);
    if (pthread_create(&th, 0, spinner, 0)) fail("signals: a spinning thread");
    while (!worker_tid) sched_yield();
    for (int round = 0; round < 100; round++) {
        unsigned long was = spins;
        while (spins == was) sched_yield(); /* running user code when the signal comes */
        tg(SIGUSR1);
        while (!sus_in) sched_yield();
        was = spins;
        nanosleep(&ms, 0);
        if (spins != was) fail("signals: the thread stays stopped in its handler");
        sus_release = 1;
        while (sus_in) sched_yield();
    }
    spin_quit = 1;
    pthread_join(th, 0);
    worker_tid = 0;
    if (pipe(fds) || pthread_create(&th, 0, reader, fds)) fail("signals: a reading thread");
    while (!worker_tid) sched_yield();
    for (int k = 1; k <= 5; k++) {
        nanosleep(&ms, 0);
        tg(SIGUSR2);
        while (usr2_seen < k) sched_yield();
    }
    if (write(fds[1], "x", 1) != 1 || pthread_join(th, &got) || (long)got != 1) fail("signals: read restarts after each handler");
    if (syscall(SYS_tgkill, getpid() + 100000, getpid(), 0) != -1 || errno != ESRCH) fail("signals: a wrong thread group is ESRCH");
    printf("rtsystem: signals ok\n");
}

int main(int argc, char **argv) {
    setvbuf(stdout, 0, _IOLBF, 0);
    cpus();
    caches();
    getcpu_case();
    sysconf_case();
    proc_case(argc, argv);
    cgroup_case();
    inet6();
    signals();
    printf("rtsystem: ok\n");
    return 0;
}
