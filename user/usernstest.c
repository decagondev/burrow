/* usernstest.c - user namespaces (W41-S08), Linux's unshare -r cases: an
 * unprivileged user makes a user namespace, reads as nobody until its maps
 * are written, may not map the host's root, writes each map once (the gid
 * map only after setgroups "deny"), is root inside and still itself
 * outside (a file it makes is its own outside), may not chown to an
 * unmapped id or call setgroups, holds no capability over the host's
 * namespaces (host name, mounts, root's files, root's processes) but does
 * over namespaces it makes (a mount and UTS namespace: a tmpfs, a host
 * name), never mounts a disk's file system, and nests a second namespace;
 * run as root, it also checks that a set-user-id root program run inside
 * gains nothing (root is not mapped there).
 * Run as root it first becomes uid and gid 1000 (Burrow's console); on the
 * host it runs as the user. Works in a fresh directory (argv[1], default
 * /tmp/usernstest). Prints "usernstest: <case> ok|FAIL", then
 * "usernstest: ok" or "FAIL". Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S08). */
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <grp.h>
#include <linux/capability.h>
#include <sched.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mount.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <sys/wait.h>
#include <unistd.h>

static int failures;
static char dir[256];
static const char *rootfile = "/etc/passwd"; /* a file root owns, on a writable disk when run as root */
static char probe[300];                      /* a set-user-id root copy of this program, when run as root */

static void check(const char *name, int ok) {
    printf("usernstest: %s %s\n", name, ok ? "ok" : "FAIL");
    fflush(stdout);
    if (!ok)
        failures++;
}

/* put writes s to path: 0, or the errno. */
static int put(const char *path, const char *s) {
    int fd = open(path, O_WRONLY);
    if (fd < 0)
        return errno;
    int r = write(fd, s, strlen(s)) == (ssize_t)strlen(s) ? 0 : errno;
    close(fd);
    return r;
}

static int has_cap(int cap) {
    struct __user_cap_header_struct h = {_LINUX_CAPABILITY_VERSION_3, 0};
    struct __user_cap_data_struct d[2];
    if (syscall(SYS_capget, &h, d) != 0)
        return 0;
    return (d[cap / 32].effective >> (cap % 32)) & 1;
}

/* inside runs in the child: everything seen from the new namespace. */
static int inside(uid_t outer, gid_t outer_g) {
    char line[64], path[300];
    check("unshare", unshare(CLONE_NEWUSER) == 0);
    check("unmapped-is-nobody", getuid() == 65534 && getgid() == 65534);
    check("map-root-refused", put("/proc/self/uid_map", "0 0 1\n") == EPERM);
    snprintf(line, sizeof line, "0 %u 1\n", (unsigned)outer_g);
    check("gid-map-needs-deny", put("/proc/self/gid_map", line) == EPERM);
    snprintf(line, sizeof line, "0 %u 1\n", (unsigned)outer);
    check("uid-map", put("/proc/self/uid_map", line) == 0);
    check("uid-map-once", put("/proc/self/uid_map", line) == EPERM);
    check("setgroups-deny", put("/proc/self/setgroups", "deny") == 0);
    snprintf(line, sizeof line, "0 %u 1\n", (unsigned)outer_g);
    check("gid-map", put("/proc/self/gid_map", line) == 0);
    check("root-inside", getuid() == 0 && geteuid() == 0 && getgid() == 0 && has_cap(CAP_SYS_ADMIN));
    char got[128] = {0};
    int fd = open("/proc/self/uid_map", O_RDONLY);
    if (fd >= 0) {
        read(fd, got, sizeof got - 1);
        close(fd);
    }
    unsigned a = 9, b = 9, c = 9;
    check("uid-map-read", sscanf(got, "%u %u %u", &a, &b, &c) == 3 && a == 0 && b == outer && c == 1);
    snprintf(path, sizeof path, "%s/made", dir);
    fd = open(path, O_WRONLY | O_CREAT | O_TRUNC, 0644);
    struct stat st;
    check("file-root-inside", fd >= 0 && fstat(fd, &st) == 0 && st.st_uid == 0 && st.st_gid == 0);
    if (fd >= 0)
        close(fd);
    check("root-file-is-nobody", stat("/proc/1", &st) == 0 && st.st_uid == 65534);
    check("chown-unmapped", chown(path, 5, -1) == -1 && errno == EINVAL);
    check("setgroups-denied", setgroups(0, NULL) == -1 && errno == EPERM);
    check("host-name-refused", sethostname("box", 3) == -1 && errno == EPERM);
    check("host-mount-refused", mount("none", dir, "tmpfs", 0, NULL) == -1 && errno == EPERM);
    check("root-file-refused", open(rootfile, O_WRONLY) == -1 && errno == EACCES);
    check("root-process-refused", kill(1, 0) == -1 && errno == EPERM);
    check("own-namespaces", unshare(CLONE_NEWNS | CLONE_NEWUTS) == 0);
    check("own-host-name", sethostname("box", 3) == 0);
    mount(NULL, "/", NULL, MS_REC | MS_PRIVATE, NULL);
    check("own-tmpfs", mount("none", dir, "tmpfs", 0, NULL) == 0 && umount(dir) == 0);
    /* Linux: EPERM (ext2 is no user namespace's to mount); Burrow mounts no
     * disk through mount(2) at all: ENODEV */
    check("disk-refused", mount("/dev/vda", dir, "ext2", 0, NULL) == -1 && (errno == EPERM || errno == ENODEV));
    pid_t g = fork();
    if (g == 0) { /* a namespace in the namespace */
        int ok = unshare(CLONE_NEWUSER) == 0 && put("/proc/self/uid_map", "5 0 1\n") == 0 && getuid() == 5;
        _exit(ok ? 0 : 1);
    }
    int ws = 1;
    waitpid(g, &ws, 0);
    check("nested", WIFEXITED(ws) && WEXITSTATUS(ws) == 0);
    if (probe[0]) { /* root's set-user-id bit: its owner has no name here, so it is ignored */
        pid_t s = fork();
        if (s == 0) {
            execl(probe, probe, "probe", (char *)NULL);
            _exit(9);
        }
        ws = 1;
        waitpid(s, &ws, 0);
        check("setuid-ignored", WIFEXITED(ws) && WEXITSTATUS(ws) == 0);
    }
    return failures ? 1 : 0;
}

/* copy makes dst a copy of src: 0 on success. */
static int copy(const char *src, const char *dst) {
    int in = open(src, O_RDONLY), out = open(dst, O_WRONLY | O_CREAT | O_TRUNC, 0755);
    char b[8192];
    ssize_t n;
    while (in >= 0 && out >= 0 && (n = read(in, b, sizeof b)) > 0)
        write(out, b, n);
    int ok = in >= 0 && out >= 0;
    close(in);
    close(out);
    return ok ? 0 : -1;
}

int main(int argc, char **argv) {
    if (argc > 1 && strcmp(argv[1], "probe") == 0)
        return geteuid() == 0 ? 0 : 1; /* 0 inside: still the caller; 65534: the host's root */
    snprintf(dir, sizeof dir, "%s", argc > 1 ? argv[1] : "/tmp/usernstest");
    mkdir(dir, 0777);
    chmod(dir, 0777);
    static char own[300];
    if (getuid() == 0) { /* Burrow's console: become a user first */
        snprintf(own, sizeof own, "%s/rootfile", dir); /* the initrd's /etc is read-only: EROFS would prove nothing */
        close(open(own, O_WRONLY | O_CREAT | O_TRUNC, 0644));
        rootfile = own;
        snprintf(probe, sizeof probe, "%s/suidprobe", dir);
        if (copy("/proc/self/exe", probe) != 0 || chmod(probe, 04755) != 0)
            probe[0] = 0;
        setgroups(0, NULL);
        if (setresgid(1000, 1000, 1000) != 0 || setresuid(1000, 1000, 1000) != 0) {
            printf("usernstest: drop FAIL\nusernstest: FAIL\n");
            return 1;
        }
    }
    uid_t outer = getuid();
    gid_t outer_g = getgid();
    pid_t c = fork();
    if (c == 0)
        _exit(inside(outer, outer_g));
    int ws = 1;
    waitpid(c, &ws, 0);
    if (!WIFEXITED(ws) || WEXITSTATUS(ws) != 0)
        failures++;
    char path[300];
    snprintf(path, sizeof path, "%s/made", dir);
    struct stat st;
    check("file-user-outside", stat(path, &st) == 0 && st.st_uid == outer && st.st_gid == outer_g);
    unlink(path);
    if (rootfile != own) /* root's own files stay: the user may not remove them */
        rmdir(dir);
    printf("usernstest: %s\n", failures ? "FAIL" : "ok");
    return failures ? 1 : 0;
}
