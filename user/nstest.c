/* nstest.c - mount, UTS and IPC namespaces (W39-S02), as root: a new UTS
 * name unseen outside (by unshare and by clone's CLONE_NEWUTS), a SysV key
 * free again in a new IPC namespace, a mount in a new mount namespace
 * unseen outside, /proc/self/ns links equal and different as they should
 * be, setns back through a /proc/self/ns descriptor (NS_GET_NSTYPE) and
 * into another process's through a pidfd, pivot_root into a tmpfs with the
 * old root unmounted, and a user refused. Each case runs in a child.
 * Usage: nstest <dir> (made when missing; on Linux run it as root inside
 * `unshare -m`). Prints "nstest: <case> ok|FAIL", then "nstest: ok" or
 * "nstest: FAIL". On the host's Linux and on Burrow.
 * Docs: docs/04-plan/waves/WAVE-39-jails.md (S02). */
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <sched.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/ipc.h>
#include <sys/mount.h>
#include <sys/shm.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <sys/utsname.h>
#include <sys/wait.h>
#include <unistd.h>

#ifndef NS_GET_NSTYPE
#define NS_GET_NSTYPE 0xb703
#endif

static int failures;
static const char *dir;

#define NEED(x) do { if (!(x)) { printf("nstest: line %d: errno %d\n", __LINE__, errno); return 1; } } while (0)

static const char *at(const char *name) {
    static char buf[8][512];
    static int i;
    char *b = buf[i++ % 8];
    snprintf(b, 512, "%s/%s", dir, name);
    return b;
}

static int node_is(const char *want) {
    struct utsname u;
    return uname(&u) == 0 && strcmp(u.nodename, want) == 0;
}

static int link_of(const char *kind, char *out, size_t n) {
    char path[64];
    snprintf(path, sizeof path, "/proc/self/ns/%s", kind);
    ssize_t len = readlink(path, out, n - 1);
    if (len <= 0) return -1;
    out[len] = 0;
    return 0;
}

/* waits for pid and says whether it exited 0 */
static int reaped(pid_t pid) {
    int st;
    return waitpid(pid, &st, 0) == pid && WIFEXITED(st) && WEXITSTATUS(st) == 0;
}

static char outside[65];

static int c_uts(void) {
    char before[128], after[128];
    NEED(link_of("uts", before, sizeof before) == 0 && strncmp(before, "uts:[", 5) == 0);
    pid_t pid = fork();
    if (pid == 0) {
        if (unshare(CLONE_NEWUTS) != 0 || sethostname("nstest", 6) != 0 || !node_is("nstest")) _exit(1);
        if (link_of("uts", after, sizeof after) != 0 || strcmp(before, after) == 0) _exit(2);
        _exit(0);
    }
    NEED(reaped(pid));
    NEED(node_is(outside));
    return 0;
}

static int c_clone(void) {
    pid_t pid = syscall(SYS_clone, CLONE_NEWUTS | SIGCHLD, 0, 0, 0, 0);
    if (pid == 0) _exit(sethostname("cloned", 6) != 0 || !node_is("cloned"));
    NEED(pid > 0 && reaped(pid));
    NEED(node_is(outside));
    return 0;
}

static int c_ipc(void) {
    int id = shmget(0x5157, 4096, IPC_CREAT | 0600);
    NEED(id >= 0);
    pid_t pid = fork();
    if (pid == 0) {
        if (shmget(0x5157, 4096, 0) < 0) _exit(1);
        if (unshare(CLONE_NEWIPC) != 0) _exit(2);
        _exit(shmget(0x5157, 4096, 0) >= 0 || errno != ENOENT ? 3 : 0);
    }
    NEED(reaped(pid));
    NEED(shmget(0x5157, 4096, 0) == id);
    NEED(shmctl(id, IPC_RMID, 0) == 0);
    return 0;
}

static int c_mnt(void) {
    struct stat st;
    NEED(mkdir(at("m"), 0755) == 0);
    pid_t pid = fork();
    if (pid == 0) {
        if (unshare(CLONE_NEWNS) != 0) _exit(1);
        if (mount(0, "/", 0, MS_REC | MS_PRIVATE, 0) != 0) _exit(2);
        if (mount("none", at("m"), "tmpfs", 0, 0) != 0) _exit(3);
        int fd = open(at("m/inside"), O_WRONLY | O_CREAT, 0644);
        _exit(fd < 0 ? 4 : 0);
    }
    NEED(reaped(pid));
    NEED(stat(at("m/inside"), &st) != 0 && errno == ENOENT);
    return 0;
}

static int c_setns(void) {
    int fd = open("/proc/self/ns/uts", O_RDONLY);
    NEED(fd >= 0);
    NEED(ioctl(fd, NS_GET_NSTYPE) == CLONE_NEWUTS);
    pid_t pid = fork();
    if (pid == 0) {
        if (unshare(CLONE_NEWUTS) != 0 || sethostname("away", 4) != 0) _exit(1);
        if (setns(fd, CLONE_NEWUTS) != 0) _exit(2);
        _exit(node_is(outside) ? 0 : 3);
    }
    NEED(reaped(pid));
    close(fd);
    return 0;
}

static int c_pidfd(void) {
    int ready[2], hold[2];
    NEED(pipe(ready) == 0 && pipe(hold) == 0);
    pid_t a = fork();
    if (a == 0) {
        char c;
        if (unshare(CLONE_NEWUTS) != 0 || sethostname("target", 6) != 0) _exit(1);
        write(ready[1], "x", 1);
        read(hold[0], &c, 1);
        _exit(0);
    }
    char c;
    NEED(read(ready[0], &c, 1) == 1);
    int pfd = syscall(SYS_pidfd_open, a, 0);
    NEED(pfd >= 0);
    pid_t b = fork();
    if (b == 0) _exit(setns(pfd, CLONE_NEWUTS) != 0 || !node_is("target"));
    NEED(reaped(b));
    write(hold[1], "x", 1);
    NEED(reaped(a));
    return 0;
}

static int c_pivot(void) {
    NEED(mkdir(at("root"), 0755) == 0);
    pid_t pid = fork();
    if (pid == 0) {
        struct stat st;
        if (unshare(CLONE_NEWNS) != 0 || mount(0, "/", 0, MS_REC | MS_PRIVATE, 0) != 0) _exit(1);
        if (mount("none", at("root"), "tmpfs", 0, 0) != 0) _exit(2);
        if (mkdir(at("root/old"), 0755) != 0 || mkdir(at("root/bin"), 0755) != 0) _exit(3);
        if (syscall(SYS_pivot_root, at("root"), at("root/old")) != 0) _exit(4);
        if (chdir("/") != 0 || stat("/bin", &st) != 0 || stat("/old/proc", &st) != 0) _exit(5);
        if (umount2("/old", MNT_DETACH) != 0) _exit(6);
        if (stat("/old/proc", &st) == 0 || errno != ENOENT) _exit(7);
        _exit(stat("/bin", &st) == 0 ? 0 : 8);
    }
    NEED(reaped(pid));
    return 0;
}

static int c_user(void) {
    int fd = open("/proc/self/ns/uts", O_RDONLY);
    NEED(fd >= 0 && setresuid(1000, 1000, 1000) == 0);
    NEED(unshare(CLONE_NEWUTS) != 0 && errno == EPERM);
    NEED(setns(fd, CLONE_NEWUTS) != 0 && errno == EPERM);
    NEED(sethostname("x", 1) != 0 && errno == EPERM);
    return 0;
}

static void run(const char *name, int (*fn)(void)) {
    fflush(stdout);
    pid_t pid = fork();
    if (pid == 0) _exit(fn());
    int ok = reaped(pid);
    printf("nstest: %s %s\n", name, ok ? "ok" : "FAIL");
    failures += !ok;
}

int main(int argc, char **argv) {
    struct utsname u;
    if (argc != 2) {
        fprintf(stderr, "usage: nstest <dir>\n");
        return 2;
    }
    dir = argv[1];
    if (mkdir(dir, 0755) != 0 && errno != EEXIST) return 2;
    if (uname(&u) != 0) return 2;
    strcpy(outside, u.nodename);
    run("uts", c_uts);
    run("clone", c_clone);
    run("ipc", c_ipc);
    run("mnt", c_mnt);
    run("setns", c_setns);
    run("pidfd", c_pidfd);
    run("pivot_root", c_pivot);
    run("user", c_user);
    printf("nstest: %s\n", failures ? "FAIL" : "ok");
    return failures != 0;
}
