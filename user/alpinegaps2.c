/* alpinegaps2.c - the calls and files W53's programs from Alpine need that
 * Burrow lacked before W53-S01, checked as Linux answers them: mlock and
 * munlock counted in /proc/self/status's VmLck (gpg, KeePassXC and pass
 * lock their secrets), mlock2's and mlockall's flags, RLIMIT_MEMLOCK 0
 * refusing a lock without CAP_IPC_LOCK, and the files GIMP, rclone and
 * restic read: /proc/sys/vm/overcommit_memory, /proc/sys/fs/pipe-max-size
 * and /proc/self/cpuset. Run as root it first becomes uid and gid 1000, as
 * alpinegaps does, so the host's user and Burrow's console see the same
 * (root has CAP_IPC_LOCK, which no limit stops). A Linux built without
 * CONFIG_PROC_PID_CPUSET (Fedora's) has no cpuset file: "skip" there, but
 * with --burrow (ports.keys) it must exist. Prints "alpinegaps2: <case>
 * ok|FAIL|skip", then "alpinegaps2: ok" or "FAIL".
 * Docs: docs/04-plan/waves/WAVE-53-alpine-programs.md (S01). */
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/resource.h>
#include <sys/syscall.h>
#include <sys/wait.h>
#include <unistd.h>

#ifndef SYS_mlock2
#define SYS_mlock2 325
#endif
#define PAGE_BYTES 4096
#define LOCK_PAGES 2
#define MLOCK_ONFAULT_FLAG 1

static int failures;

static void check(const char *name, int ok) {
    printf("alpinegaps2: %s %s\n", name, ok ? "ok" : "FAIL");
    fflush(stdout);
    if (!ok)
        failures++;
}

static int read_text(const char *path, char *b, int n) {
    int fd = open(path, O_RDONLY);
    if (fd < 0)
        return -1;
    int k = read(fd, b, n - 1);
    close(fd);
    b[k > 0 ? k : 0] = 0;
    return k;
}

/* locked_kb is VmLck from /proc/self/status, or -1. */
static long locked_kb(void) {
    static char st[8192];
    if (read_text("/proc/self/status", st, sizeof st) <= 0)
        return -1;
    char *at = strstr(st, "\nVmLck:");
    return at ? strtol(at + 7, NULL, 10) : -1;
}

static void lock_cases(void) {
    char *buf = mmap(NULL, LOCK_PAGES * PAGE_BYTES, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
    long before = locked_kb();
    int locked = buf != MAP_FAILED && mlock(buf, LOCK_PAGES * PAGE_BYTES) == 0;
    long during = locked_kb();
    int unlocked = locked && munlock(buf, LOCK_PAGES * PAGE_BYTES) == 0;
    check("mlock-vmlck", before >= 0 && locked && during == before + LOCK_PAGES * PAGE_BYTES / 1024);
    check("munlock-vmlck", unlocked && locked_kb() == before);
    check("mlock2-onfault", syscall(SYS_mlock2, buf, PAGE_BYTES, MLOCK_ONFAULT_FLAG) == 0 && munlock(buf, PAGE_BYTES) == 0);
    errno = 0;
    check("mlock2-bad-flag", syscall(SYS_mlock2, buf, PAGE_BYTES, 0x80) == -1 && errno == EINVAL);
    errno = 0;
    check("mlockall-no-flag", mlockall(0) == -1 && errno == EINVAL);
    check("munlockall", munlockall() == 0 && locked_kb() == before);
    errno = 0;
    check("mlock-unmapped", munmap(buf, LOCK_PAGES * PAGE_BYTES) == 0 && mlock(buf, PAGE_BYTES) == -1 && errno == ENOMEM);
}

/* limit_child: with RLIMIT_MEMLOCK 0 and no CAP_IPC_LOCK, a lock is EPERM. */
static int limit_child(void) {
    struct rlimit none = {0, 0};
    static char page[PAGE_BYTES] __attribute__((aligned(PAGE_BYTES)));
    if (setrlimit(RLIMIT_MEMLOCK, &none) != 0)
        return 2;
    errno = 0;
    return mlock(page, PAGE_BYTES) == -1 && errno == EPERM ? 0 : 3;
}

static int in_child(int (*fn)(void)) {
    pid_t pid = fork();
    if (pid == 0)
        _exit(fn());
    int status = 0;
    return pid > 0 && waitpid(pid, &status, 0) == pid && WIFEXITED(status) && WEXITSTATUS(status) == 0;
}

int main(int argc, char **argv) {
    int burrow = argc > 1 && strcmp(argv[1], "--burrow") == 0;
    if (getuid() == 0 && (setgid(1000) != 0 || setuid(1000) != 0)) {
        printf("alpinegaps2: FAIL (could not become 1000)\n");
        return 1;
    }
    lock_cases();
    check("memlock-limit-zero", in_child(limit_child));
    char b[64];
    check("overcommit-memory", read_text("/proc/sys/vm/overcommit_memory", b, sizeof b) > 0 && b[0] >= '0' && b[0] <= '2');
    check("pipe-max-size", read_text("/proc/sys/fs/pipe-max-size", b, sizeof b) > 0 && atol(b) >= PAGE_BYTES);
    int k = read_text("/proc/self/cpuset", b, sizeof b);
    if (k < 0 && errno == ENOENT && !burrow)
        printf("alpinegaps2: cpuset skip\n");
    else
        check("cpuset", k > 0 && b[0] == '/');
    printf("alpinegaps2: %s\n", failures ? "FAIL" : "ok");
    return failures != 0;
}
