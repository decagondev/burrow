/* pidnstest.c - pid namespaces (W39-S03), as root: the first process in a
 * new namespace is 1 with no parent and its child 2 with parent 1; an
 * orphan inside is adopted by 1; a pid from outside is not found inside;
 * init drops a SIGTERM from inside that it has no handler for; when init
 * ends, the rest of the namespace is killed; a proc mount inside lists
 * only the namespace (self is 1, NSpid one number) while outside the
 * child's NSpid has two. Each case runs in a child. Usage: pidnstest (on
 * Linux as root inside `unshare -m`). Prints "pidnstest: <case> ok|FAIL",
 * then "pidnstest: ok" or "pidnstest: FAIL". On the host's Linux and on
 * Burrow. Docs: docs/04-plan/waves/WAVE-39-jails.md (S03). */
#define _GNU_SOURCE
#include <dirent.h>
#include <errno.h>
#include <fcntl.h>
#include <sched.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mount.h>
#include <sys/wait.h>
#include <time.h>
#include <unistd.h>

static int failures;

#define NEED(x) do { if (!(x)) { printf("pidnstest: line %d: errno %d\n", __LINE__, errno); return 1; } } while (0)

static int reaped(pid_t pid) {
    int st;
    return waitpid(pid, &st, 0) == pid && WIFEXITED(st) && WEXITSTATUS(st) == 0;
}

static void nap(int ms) {
    struct timespec t = {ms / 1000, (ms % 1000) * 1000000L};
    nanosleep(&t, 0);
}

/* inside runs fn as the init of a new pid namespace: its exit status */
static int inside(int (*fn)(void)) {
    if (unshare(CLONE_NEWPID) != 0) return 0;
    pid_t pid = fork();
    if (pid == 0) _exit(fn());
    int st = 0;
    if (pid <= 1 || waitpid(pid, &st, 0) != pid) return 0;
    if (!WIFEXITED(st) || WEXITSTATUS(st) != 0)
        printf("pidnstest: init pid %d: status 0x%x\n", pid, st);
    return WIFEXITED(st) && WEXITSTATUS(st) == 0;
}

static int i_numbers(void) {
    if (getpid() != 1 || getppid() != 0) return 1;
    pid_t c = fork();
    if (c == 0) _exit(getpid() == 2 && getppid() == 1 ? 0 : 1);
    return c == 2 && reaped(c) ? 0 : 2;
}

static int c_numbers(void) { NEED(inside(i_numbers)); return 0; }

static int i_orphan(void) {
    int fds[2];
    if (pipe(fds) != 0) return 1;
    pid_t a = fork();
    if (a == 0) {
        if (fork() == 0) {
            for (int i = 0; i < 200 && getppid() != 1; i++) nap(10);
            write(fds[1], getppid() == 1 ? "1" : "x", 1);
            _exit(0);
        }
        _exit(0); /* its child is an orphan now */
    }
    reaped(a);
    char c = 0;
    if (read(fds[0], &c, 1) != 1 || c != '1') return 2;
    while (wait(0) > 0) /* init reaps the orphan */
        ;
    return 0;
}

static int c_orphan(void) { NEED(inside(i_orphan)); return 0; }

static pid_t outer;

static int i_outside(void) { return kill(outer, 0) == 0 || errno != ESRCH; }

static int c_outside(void) {
    outer = getppid(); /* the test's own runner: alive, never pid 1 or 2 inside */
    NEED(inside(i_outside));
    return 0;
}

static int i_signal(void) {
    pid_t c = fork();
    if (c == 0) _exit(kill(1, SIGTERM) == 0 ? 0 : 1);
    if (!reaped(c)) return 1;
    nap(50);
    return 0; /* still here: the signal was dropped */
}

static int c_signal(void) { NEED(inside(i_signal)); return 0; }

static int c_death(void) {
    int fds[2];
    NEED(pipe(fds) == 0);
    NEED(unshare(CLONE_NEWPID) == 0);
    pid_t init = fork();
    if (init == 0) {
        if (fork() == 0) { /* holds the pipe's write end until it is killed */
            close(fds[0]);
            write(fds[1], "r", 1);
            for (;;) pause();
        }
        close(fds[1]);
        char c;
        read(fds[0], &c, 1);
        _exit(0); /* init ends: its namespace goes with it */
    }
    close(fds[1]);
    NEED(reaped(init));
    char buf[4];
    int n;
    while ((n = read(fds[0], buf, sizeof buf)) > 0) /* "r", then end of file once the sleeper is killed */
        ;
    NEED(n == 0);
    return 0;
}

static int count_pids(const char *dir) {
    DIR *d = opendir(dir);
    int n = 0;
    struct dirent *e;
    if (!d) return -1;
    while ((e = readdir(d)))
        if (e->d_name[0] >= '0' && e->d_name[0] <= '9') n++;
    closedir(d);
    return n;
}

static int has_line(const char *path, const char *want) {
    char b[4096] = {0};
    int fd = open(path, O_RDONLY);
    if (fd < 0) return 0;
    read(fd, b, sizeof b - 1);
    close(fd);
    return strstr(b, want) != 0;
}

static int i_proc(void) {
    char self[32] = {0};
    if (mount(0, "/", 0, MS_REC | MS_PRIVATE, 0) != 0) return 1;
    if (mount("proc", "/proc", "proc", 0, 0) != 0) return 2;
    if (readlink("/proc/self", self, sizeof self - 1) <= 0 || strcmp(self, "1") != 0) return 3;
    if (count_pids("/proc") != 1) return 4;
    if (!has_line("/proc/self/status", "NSpid:\t1\n")) return 5;
    return 0;
}

static int c_proc(void) {
    char path[64], want[64];
    NEED(unshare(CLONE_NEWPID | CLONE_NEWNS) == 0);
    int go[2];
    NEED(pipe(go) == 0);
    pid_t init = fork();
    if (init == 0) {
        char c;
        read(go[0], &c, 1); /* the parent looks first */
        _exit(i_proc());
    }
    snprintf(path, sizeof path, "/proc/%d/status", init);
    snprintf(want, sizeof want, "NSpid:\t%d\t1\n", init);
    int outside_ok = has_line(path, want);
    write(go[1], "g", 1);
    NEED(reaped(init));
    NEED(outside_ok);
    return 0;
}

static void run(const char *name, int (*fn)(void)) {
    fflush(stdout);
    pid_t pid = fork();
    if (pid == 0) _exit(fn());
    int ok = reaped(pid);
    printf("pidnstest: %s %s\n", name, ok ? "ok" : "FAIL");
    failures += !ok;
}

int main(void) {
    run("numbers", c_numbers);
    run("orphan", c_orphan);
    run("outside", c_outside);
    run("signal", c_signal);
    run("death", c_death);
    run("proc", c_proc);
    printf("pidnstest: %s\n", failures ? "FAIL" : "ok");
    return failures != 0;
}
