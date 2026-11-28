/* audittest.c - the kernel's audit records (W37-S02), run as root on
 * Burrow: a child sets its login uid, waits, and once the parent has
 * written a rule for its pid to /dev/audit makes a fixed list of raw
 * system calls (on the dispatcher and in goroutines, paths, a socket
 * address, a credential change, a refused open, an execve that fails,
 * exit_group). The parent then reads /dev/audit and wants exactly that
 * list, in order, for the child's pid, with the fields each call should
 * carry. Prints "audittest: <check> ok" lines and "audittest: ok", or
 * "audittest: FAIL ..." and exits 1. "audittest rules" (W37-S03) wants
 * the rules auditctl loaded in ports-smoke (-w /tmp/aw -p wa -k watchkey,
 * and getppid by root -k callkey) to record exactly a child's writing
 * open and chmod of /tmp/aw and its getppid, with their keys, and not its
 * read-only open or getpid. Burrow only: Linux's audit is a netlink
 * socket, not /dev/audit. Docs: docs/04-plan/waves/WAVE-37-audit.md. */
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/syscall.h>
#include <sys/un.h>
#include <sys/wait.h>
#include <unistd.h>

#define AT_FDCWD_ (-100)
#define BUF_BYTES (1 << 20)

static int failed;
#define FAIL(...) do { printf("audittest: FAIL "); printf(__VA_ARGS__); printf("\n"); failed = 1; } while (0)

/* The calls the child makes after the rule, in order, and a field each
 * record must carry (0: none beyond the number). */
static const struct { long nr; const char *want; } calls[] = {
    { SYS_getpid, "\"success\":true" },
    { SYS_getuid, "\"result\":0" },
    { SYS_openat, "\"path\":\"/bin/audittest\"" },
    { SYS_close, "\"success\":true" },
    { SYS_openat, "\"path\":\"/nope\"" },
    { SYS_mkdirat, "\"path\":\"/tmp/auditdir\"" },
    { SYS_unlinkat, "\"path\":\"/tmp/auditdir\"" },
    { SYS_socket, "\"success\":true" },
    { SYS_connect, "\"saddr\":\"unix \\\"/tmp/nosock\\\"\"" },
    { SYS_close, 0 },
    { SYS_setresuid, "\"cred_after\"" },
    { SYS_openat, "\"denied\":true" },
    { SYS_execve, "\"argv\":[\"/nope\",\"x\"]" },
    { SYS_exit_group, 0 },
};
#define NCALLS (sizeof calls / sizeof calls[0])

static void child(int go, int ready) {
    int lf = open("/proc/self/loginuid", O_WRONLY);
    if (lf < 0 || write(lf, "1000", 4) != 4) _exit(2);
    close(lf);
    if (write(ready, "r", 1) != 1) _exit(5); /* before the rule: not recorded */
    char c;
    if (read(go, &c, 1) != 1) _exit(3);
    /* from here only raw calls, each one in calls[] */
    syscall(SYS_getpid);
    syscall(SYS_getuid);
    long fd = syscall(SYS_openat, AT_FDCWD_, "/bin/audittest", O_RDONLY);
    syscall(SYS_close, fd);
    syscall(SYS_openat, AT_FDCWD_, "/nope", O_RDONLY);
    syscall(SYS_mkdirat, AT_FDCWD_, "/tmp/auditdir", 0700);
    syscall(SYS_unlinkat, AT_FDCWD_, "/tmp/auditdir", AT_REMOVEDIR);
    long s = syscall(SYS_socket, AF_UNIX, SOCK_STREAM, 0);
    struct sockaddr_un a = { .sun_family = AF_UNIX, .sun_path = "/tmp/nosock" };
    syscall(SYS_connect, s, &a, sizeof a);
    syscall(SYS_close, s);
    syscall(SYS_setresuid, 1000, 1000, 1000);
    syscall(SYS_openat, AT_FDCWD_, "/dev/audit", O_RDONLY);
    char *argv[] = { "/nope", "x", 0 };
    syscall(SYS_execve, "/nope", argv, (char *[]){ 0 });
    syscall(SYS_exit_group, 0);
}

/* Each of the child's syscall records in order must match calls[]. */
static void check(char *buf, int pid) {
    char me[32];
    snprintf(me, sizeof me, "\"pid\":%d,", pid);
    size_t i = 0;
    for (char *line = strtok(buf, "\n"); line; line = strtok(0, "\n")) {
        if (!strstr(line, "\"type\":\"syscall\"") || !strstr(line, me)) continue;
        if (i == 0 && strstr(line, "\"syscall\":0,")) continue; /* its wait, if the rule came first */
        if (i >= NCALLS) { FAIL("an extra record: %s", line); return; }
        char nr[32];
        snprintf(nr, sizeof nr, "\"syscall\":%ld,", calls[i].nr);
        if (!strstr(line, nr)) { FAIL("record %zu is not call %ld: %s", i, calls[i].nr, line); return; }
        if (calls[i].want && !strstr(line, calls[i].want)) { FAIL("record %zu lacks %s: %s", i, calls[i].want, line); return; }
        if (!strstr(line, "\"auid\":1000")) { FAIL("record %zu lacks the login uid: %s", i, line); return; }
        i++;
    }
    if (i != NCALLS) FAIL("%zu of %zu calls recorded", i, NCALLS);
    else printf("audittest: %zu calls in order ok\n", i);
}

/* readall drains /dev/audit (O_NONBLOCK) into a new buffer. */
static char *readall(int dev) {
    char *buf = malloc(BUF_BYTES);
    size_t got = 0;
    for (;;) {
        ssize_t r = read(dev, buf + got, BUF_BYTES - 1 - got);
        if (r <= 0) break;
        got += (size_t)r;
    }
    buf[got] = 0;
    return buf;
}

static void rules_child(void) {
    long fd = syscall(SYS_openat, AT_FDCWD_, "/tmp/aw", O_WRONLY | O_CREAT, 0600);
    syscall(SYS_close, fd);
    fd = syscall(SYS_openat, AT_FDCWD_, "/tmp/aw", O_RDONLY);
    syscall(SYS_close, fd);
    syscall(SYS_chmod, "/tmp/aw", 0644);
    syscall(SYS_getpid);
    syscall(SYS_getppid);
    syscall(SYS_exit_group, 0);
}

static int rules(void) {
    int dev = open("/dev/audit", O_RDONLY | O_NONBLOCK);
    if (dev < 0) { printf("audittest: FAIL no /dev/audit\n"); return 1; }
    pid_t pid = fork();
    if (pid == 0) rules_child();
    int st;
    waitpid(pid, &st, 0);
    char *buf = readall(dev);
    static const struct { long nr; const char *key; } want[] = {
        { SYS_openat, "\"key\":[\"watchkey\"]" },
        { SYS_chmod, "\"key\":[\"watchkey\"]" },
        { SYS_getppid, "\"key\":[\"callkey\"]" },
    };
    char me[32];
    snprintf(me, sizeof me, "\"pid\":%d,", pid);
    size_t i = 0;
    for (char *line = strtok(buf, "\n"); line; line = strtok(0, "\n")) {
        if (!strstr(line, "\"type\":\"syscall\"") || !strstr(line, me)) continue;
        char nr[32];
        snprintf(nr, sizeof nr, "\"syscall\":%ld,", i < 3 ? want[i].nr : -1L);
        if (i >= 3 || !strstr(line, nr) || !strstr(line, want[i].key)) {
            FAIL("record %zu: %s", i, line);
            return 1;
        }
        i++;
    }
    if (i != 3) { FAIL("%zu of 3 records", i); return 1; }
    printf("audittest: rules ok\n");
    return 0;
}

int main(int argc, char **argv) {
    setvbuf(stdout, 0, _IONBF, 0);
    if (argc > 1 && strcmp(argv[1], "rules") == 0) return rules();
    int dev = open("/dev/audit", O_RDWR | O_NONBLOCK);
    if (dev < 0) { printf("audittest: FAIL no /dev/audit\n"); return 1; }
    int go[2], ready[2];
    if (pipe(go) != 0 || pipe(ready) != 0) return 1;
    pid_t pid = fork();
    if (pid == 0) { close(go[1]); close(ready[0]); child(go[0], ready[1]); _exit(4); }
    close(go[0]);
    close(ready[1]);
    char c;
    if (read(ready[0], &c, 1) != 1) FAIL("the child never got ready");
    char rule[64];
    int n = snprintf(rule, sizeof rule, "-a always,exit -F pid=%d\n", pid);
    if (write(dev, rule, n) != n) FAIL("the rule was refused: %s", strerror(errno));
    if (write(dev, "-a sometimes\n", 13) != -1) FAIL("a bad rule was taken");
    write(go[1], "g", 1);
    int st;
    waitpid(pid, &st, 0);
    if (write(dev, "-D\n", 3) != 3) FAIL("-D");
    char *buf = malloc(BUF_BYTES);
    size_t got = 0;
    for (;;) {
        ssize_t r = read(dev, buf + got, BUF_BYTES - 1 - got);
        if (r <= 0) break;
        got += (size_t)r;
    }
    buf[got] = 0;
    if (!strstr(buf, "\"op\":\"start\"")) FAIL("no start record");
    if (!strstr(buf, "\"op\":\"config\"")) FAIL("no config record");
    else printf("audittest: config recorded ok\n");
    check(buf, pid);
    if (failed) return 1;
    printf("audittest: ok\n");
    return 0;
}
