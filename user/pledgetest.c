/* pledgetest.c - pledge(2) and unveil(2) on Burrow (W38-S04), after
 * OpenBSD's regress tests that apply to Linux's calls: each case runs in a
 * child and wants an answer or a death by SIGABRT. Promises: a stdio
 * program killed at open, "error"'s ENOSYS, rpath's reads and not writes,
 * promises that only shrink, an unknown promise, execpromises applied
 * after execve, exec and fork wanting their promises, PROT_EXEC, socket
 * domains, threads under stdio. unveil: a directory's r and rwc, a path
 * outside refused, the lock, pledge without "unveil" locking it, unveil
 * dropped at execve. Prints "pledgetest: <case> ok|FAIL" lines, then
 * "pledgetest: ok" or "pledgetest: FAIL". Burrow only: Linux has no pledge.
 * Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S04). */
#define _GNU_SOURCE
#include <burrow/pledge.h>
#include <errno.h>
#include <fcntl.h>
#include <pthread.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/wait.h>
#include <unistd.h>

static int failures;
static char dir[256], file[300], self[256];

#define NEED(x) do { if (!(x)) return __LINE__; } while (0)
#define ABORTED (-1000) /* a case's wish: the child dies by SIGABRT */

/* run f in a child; want 0 (it returned 0) or ABORTED. */
static void child(const char *name, int (*f)(void), int want) {
    pid_t pid = fork();
    if (pid == 0) {
        int line = f();
        if (line)
            printf("pledgetest: %s failed at line %d (errno %d)\n", name, line, errno);
        _exit(line ? 1 : 0);
    }
    int st;
    waitpid(pid, &st, 0);
    int okay = want == ABORTED ? WIFSIGNALED(st) && WTERMSIG(st) == SIGABRT
                               : WIFEXITED(st) && WEXITSTATUS(st) == 0;
    if (!okay)
        printf("pledgetest: %s: status %#x\n", name, st);
    printf("pledgetest: %s %s\n", name, okay ? "ok" : "FAIL");
    failures += !okay;
}

static int stdio_open(void) {
    NEED(pledge("stdio", NULL) == 0);
    NEED(getpid() > 0);
    open("/etc/passwd", O_RDONLY); /* killed here */
    return __LINE__;
}

/* BUG-0297: stdio's first write to stdout asks whether it is a terminal */
static int stdio_prints(void) {
    NEED(freopen("/dev/null", "w", stdout) != NULL);
    NEED(pledge("stdio", NULL) == 0);
    NEED(printf("x\n") == 2 && fflush(stdout) == 0);
    NEED(isatty(1) == 0);
    return 0;
}

static int error_promise(void) {
    NEED(pledge("stdio error", NULL) == 0);
    NEED(open("/etc/passwd", O_RDONLY) == -1 && errno == ENOSYS);
    NEED(getppid() > 0);
    return 0;
}

static int rpath_reads(void) {
    NEED(pledge("stdio rpath", NULL) == 0);
    int fd = open(file, O_RDONLY);
    NEED(fd >= 0 && close(fd) == 0);
    open(file, O_WRONLY); /* killed */
    return __LINE__;
}

static int shrink(void) {
    NEED(pledge("stdio rpath wpath", NULL) == 0);
    NEED(pledge("stdio rpath wpath cpath", NULL) == -1 && errno == EPERM);
    NEED(pledge("stdio rpath", NULL) == 0);
    NEED(pledge("stdio tmppath", NULL) == -1 && errno == EINVAL);
    NEED(pledge("stdio bogus", NULL) == -1 && errno == EINVAL);
    NEED(pledge(NULL, NULL) == 0);
    return 0;
}

static int execpromises(void) {
    NEED(pledge(NULL, "stdio") == 0);
    int fd = open(file, O_RDONLY); /* the program itself is not pledged */
    NEED(fd >= 0);
    execl(self, self, "--open", file, (char *)0);
    return __LINE__;
}

static int exec_wants_exec(void) {
    NEED(pledge("stdio rpath", NULL) == 0);
    execl(self, self, "--noop", (char *)0); /* killed */
    return __LINE__;
}

static int fork_wants_proc(void) {
    NEED(pledge("stdio", NULL) == 0);
    fork(); /* killed */
    return __LINE__;
}

static int fork_with_proc(void) {
    NEED(pledge("stdio proc", NULL) == 0);
    pid_t pid = fork();
    if (pid == 0)
        _exit(7);
    int st;
    NEED(pid > 0 && waitpid(pid, &st, 0) == pid && WEXITSTATUS(st) == 7);
    return 0;
}

static int prot_exec(void) {
    NEED(pledge("stdio", NULL) == 0);
    NEED(mmap(0, 4096, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0) != MAP_FAILED);
    mmap(0, 4096, PROT_READ | PROT_EXEC, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0); /* killed */
    return __LINE__;
}

static int domains(void) {
    NEED(pledge("stdio inet", NULL) == 0);
    int s = socket(AF_INET, SOCK_STREAM, 0);
    NEED(s >= 0 && close(s) == 0);
    socket(AF_UNIX, SOCK_STREAM, 0); /* killed */
    return __LINE__;
}

static void *thread_main(void *arg) { return arg; }

static int threads(void) {
    NEED(pledge("stdio", NULL) == 0);
    pthread_t t;
    void *r;
    NEED(pthread_create(&t, 0, thread_main, (void *)42) == 0 && pthread_join(t, &r) == 0 && r == (void *)42);
    return 0;
}

static int unveil_read(void) {
    NEED(unveil(dir, "r") == 0);
    int fd = open(file, O_RDONLY);
    NEED(fd >= 0 && close(fd) == 0);
    NEED(open("/etc/passwd", O_RDONLY) == -1 && errno == EACCES);
    NEED(open(file, O_WRONLY) == -1 && errno == EACCES);
    NEED(unveil("/etc/passwd", "r") == 0); /* the view grows until locked */
    fd = open("/etc/passwd", O_RDONLY);
    NEED(fd >= 0 && close(fd) == 0);
    return 0;
}

static int unveil_create(void) {
    char p[400];
    snprintf(p, sizeof p, "%s/new", dir);
    NEED(unveil(dir, "rwc") == 0);
    int fd = open(p, O_WRONLY | O_CREAT | O_TRUNC, 0644);
    NEED(fd >= 0 && close(fd) == 0 && unlink(p) == 0);
    NEED(mkdir("/tmp/pledgetest-outside", 0755) == -1 && errno == EACCES);
    return 0;
}

static int unveil_lock(void) {
    NEED(unveil(dir, "r") == 0 && unveil(NULL, NULL) == 0);
    NEED(unveil("/etc", "r") == -1 && errno == EPERM);
    return 0;
}

static int pledge_locks_unveil(void) {
    NEED(unveil(dir, "r") == 0 && pledge("stdio rpath", NULL) == 0);
    NEED(unveil("/etc", "r") == -1 && errno == EPERM);
    return 0;
}

static int pledge_keeps_unveil(void) {
    NEED(pledge("stdio rpath unveil", NULL) == 0 && unveil(dir, "r") == 0);
    NEED(unveil("/etc", "r") == 0);
    return 0;
}

static int unveil_dropped_at_exec(void) {
    NEED(unveil(dir, "r") == 0 && unveil(self, "rx") == 0);
    execl(self, self, "--open", "/etc/passwd", (char *)0); /* the new program sees everything */
    return __LINE__;
}

int main(int argc, char **argv) {
    if (argc > 1 && strcmp(argv[1], "--noop") == 0)
        return 0;
    if (argc > 2 && strcmp(argv[1], "--open") == 0) { /* exit 0 if it may open argv[2] */
        int fd = open(argv[2], O_RDONLY);
        return fd >= 0 ? 0 : 1;
    }
    if (argc < 2) {
        fprintf(stderr, "usage: pledgetest <dir>\n");
        return 2;
    }
    setvbuf(stdout, NULL, _IONBF, 0);
    snprintf(dir, sizeof dir, "%s/pledgetest", argv[1]);
    snprintf(file, sizeof file, "%s/f", dir);
    ssize_t n = readlink("/proc/self/exe", self, sizeof self - 1);
    self[n > 0 ? n : 0] = 0;
    mkdir(dir, 0755);
    int fd = open(file, O_WRONLY | O_CREAT | O_TRUNC, 0644);
    printf("pledgetest: setup %s\n", fd >= 0 && write(fd, "x", 1) == 1 && n > 0 ? "ok" : "FAIL");
    close(fd);
    child("stdio-open", stdio_open, ABORTED);
    child("error", error_promise, 0);
    child("rpath", rpath_reads, ABORTED);
    child("shrink", shrink, 0);
    child("execpromises", execpromises, ABORTED);
    child("exec", exec_wants_exec, ABORTED);
    child("fork", fork_wants_proc, ABORTED);
    child("proc", fork_with_proc, 0);
    child("prot-exec", prot_exec, ABORTED);
    child("domains", domains, ABORTED);
    child("threads", threads, 0);
    child("unveil-read", unveil_read, 0);
    child("unveil-create", unveil_create, 0);
    child("unveil-lock", unveil_lock, 0);
    child("pledge-locks", pledge_locks_unveil, 0);
    child("pledge-unveil", pledge_keeps_unveil, 0);
    child("unveil-exec", unveil_dropped_at_exec, 0);
    child("stdio-prints", stdio_prints, 0);
    printf("pledgetest: %s\n", failures ? "FAIL" : "ok");
    return failures != 0;
}
