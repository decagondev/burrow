/* alpinegaps.c - the calls and files Alpine's programs need that Burrow
 * lacked before W52-S02, checked as Linux answers them: openat2's checks
 * and RESOLVE_IN_ROOT, BENEATH, NO_SYMLINKS and NO_MAGICLINKS (bubblewrap),
 * mount_setattr making a mount read-only and back (bubblewrap; in a user
 * and mount namespace of its own), fchmodat2 on a link (apk), pwritev2 at
 * -1 and with RWF_APPEND and RWF_NOAPPEND, preadv2 and readahead (Firefox),
 * a SysV segment's owners as IPC_STAT reports them outside and inside a
 * user namespace (Xorg's MIT-SHM check), user namespaces three deep
 * (podman's, keep-id's, bubblewrap's), /proc/sys/kernel/random/boot_id
 * (Qt) and cpu0's topology/core_cpus_list (Firefox).
 * Run as root it first becomes uid and gid 1000, as usernstest does, so the
 * host's user and Burrow's console see the same. Works in a fresh
 * directory (argv[1], default /tmp/alpinegaps). Prints "alpinegaps: <case>
 * ok|FAIL" (RWF_NOAPPEND is "skip" on a Linux before 6.9), then
 * "alpinegaps: ok" or "FAIL". Docs: docs/04-plan/waves/WAVE-52-alpine-containers.md (S02). */
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <linux/mount.h>
#include <linux/openat2.h>
#include <sched.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ipc.h>
#include <sys/mount.h>
#include <sys/shm.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <sys/uio.h>
#include <sys/vfs.h>
#include <sys/wait.h>
#include <unistd.h>

#ifndef SYS_openat2
#define SYS_openat2 437
#endif
#ifndef SYS_mount_setattr
#define SYS_mount_setattr 442
#endif
#ifndef SYS_fchmodat2
#define SYS_fchmodat2 452
#endif
#ifndef RWF_APPEND
#define RWF_APPEND 0x10
#endif
#ifndef RWF_NOAPPEND
#define RWF_NOAPPEND 0x20
#endif
#define OVERLAYFS_MAGIC 0x794c7630 /* linux/magic.h's OVERLAYFS_SUPER_MAGIC */

static int failures;
static char dir[256];

static void check(const char *name, int ok) {
    printf("alpinegaps: %s %s\n", name, ok ? "ok" : "FAIL");
    fflush(stdout);
    if (!ok)
        failures++;
}

static const char *at(const char *rel) {
    static char p[4][320];
    static int i;
    i = (i + 1) % 4;
    snprintf(p[i], sizeof p[i], "%s/%s", dir, rel);
    return p[i];
}

static int put(const char *path, const char *s) {
    int fd = open(path, O_WRONLY | O_CREAT | O_TRUNC, 0644);
    if (fd < 0)
        return errno;
    int r = write(fd, s, strlen(s)) == (ssize_t)strlen(s) ? 0 : errno;
    close(fd);
    return r;
}

/* oa2 is openat2 read-only with resolve; the descriptor or -errno. */
static int oa2(int dfd, const char *name, unsigned long long resolve) {
    struct open_how h = {.flags = O_RDONLY, .resolve = resolve};
    long r = syscall(SYS_openat2, dfd, name, &h, sizeof h);
    return r < 0 ? -errno : (int)r;
}

/* reads is whether fd holds want (and closes it). */
static int reads(int fd, const char *want) {
    char b[64] = {0};
    if (fd < 0)
        return 0;
    ssize_t n = read(fd, b, sizeof b - 1);
    close(fd);
    return n == (ssize_t)strlen(want) && memcmp(b, want, n) == 0;
}

static void openat2_cases(void) {
    struct open_how h = {.flags = O_RDONLY};
    errno = 0;
    check("openat2-short", syscall(SYS_openat2, AT_FDCWD, "/", &h, 16) < 0 && errno == EINVAL);
    h.resolve = RESOLVE_BENEATH | RESOLVE_IN_ROOT;
    check("openat2-beneath-and-in-root", syscall(SYS_openat2, AT_FDCWD, "/", &h, sizeof h) < 0 && errno == EINVAL);
    h.resolve = 0, h.mode = 0644;
    check("openat2-mode-without-creat", syscall(SYS_openat2, AT_FDCWD, "/", &h, sizeof h) < 0 && errno == EINVAL);
    mkdir(at("r"), 0755), mkdir(at("r/etc"), 0755);
    put(at("r/etc/f"), "inside");
    symlink("/etc", at("r/abs"));
    int r = open(at("r"), O_RDONLY | O_DIRECTORY);
    check("openat2-in-root", reads(oa2(r, "/etc/f", RESOLVE_IN_ROOT), "inside") &&
                                 reads(oa2(r, "abs/f", RESOLVE_IN_ROOT), "inside") &&
                                 reads(oa2(r, "../../../etc/f", RESOLVE_IN_ROOT), "inside"));
    check("openat2-beneath", reads(oa2(r, "etc/f", RESOLVE_BENEATH), "inside") && oa2(r, "../r/etc/f", RESOLVE_BENEATH) == -EXDEV &&
                                 oa2(r, "/etc/f", RESOLVE_BENEATH) == -EXDEV && oa2(r, "abs/f", RESOLVE_BENEATH) == -EXDEV);
    check("openat2-no-symlinks", oa2(r, "abs/f", RESOLVE_NO_SYMLINKS) == -ELOOP);
    char self[64];
    snprintf(self, sizeof self, "/proc/self/fd/%d", r);
    int m = oa2(AT_FDCWD, self, RESOLVE_NO_MAGICLINKS), s = oa2(AT_FDCWD, "/proc/self/status", RESOLVE_NO_MAGICLINKS);
    check("openat2-no-magiclinks", m == -ELOOP && s >= 0); /* self is a plain link, a descriptor's is magic */
    if (s >= 0)
        close(s);
    close(r);
}

/* in_ns runs fn in a child in a user namespace of its own, root inside. */
static int in_ns(int flags, int (*fn)(void)) {
    uid_t u = getuid();
    gid_t g = getgid();
    pid_t pid = fork();
    if (pid == 0) {
        char line[32];
        if (unshare(CLONE_NEWUSER | flags) != 0)
            _exit(2);
        snprintf(line, sizeof line, "0 %u 1\n", (unsigned)u);
        int ok = put("/proc/self/uid_map", line) == 0 && put("/proc/self/setgroups", "deny") == 0;
        snprintf(line, sizeof line, "0 %u 1\n", (unsigned)g);
        _exit(ok && put("/proc/self/gid_map", line) == 0 ? fn() : 3);
    }
    int st = 0;
    waitpid(pid, &st, 0);
    return WIFEXITED(st) && WEXITSTATUS(st) == 0;
}

static int setattr(const char *path, unsigned long long set, unsigned long long clr) {
    struct mount_attr a = {.attr_set = set, .attr_clr = clr};
    return syscall(SYS_mount_setattr, AT_FDCWD, path, 0, &a, sizeof a) == 0 ? 0 : errno;
}

static int mount_setattr_child(void) {
    mkdir(at("m"), 0755);
    if (mount("none", at("m"), "tmpfs", 0, NULL) != 0)
        return 4;
    if (setattr(at("m"), MOUNT_ATTR_RDONLY, 0) != 0 || put(at("m/f"), "x") != EROFS)
        return 5;
    if (setattr(at("m"), 0, MOUNT_ATTR_RDONLY) != 0 || put(at("m/f"), "x") != 0)
        return 6;
    return setattr(at("r"), MOUNT_ATTR_RDONLY, 0) == EINVAL ? 0 : 7; /* not a mount point */
}

static void file_cases(void) {
    put(at("f"), "x");
    symlink(at("f"), at("l"));
    errno = 0;
    check("fchmodat2-link", syscall(SYS_fchmodat2, AT_FDCWD, at("l"), 0600, AT_SYMLINK_NOFOLLOW) < 0 && errno == EOPNOTSUPP);
    struct stat st;
    check("fchmodat2-file", syscall(SYS_fchmodat2, AT_FDCWD, at("f"), 0600, AT_SYMLINK_NOFOLLOW) == 0 &&
                                stat(at("f"), &st) == 0 && (st.st_mode & 0777) == 0600);
    put(at("v"), "abcdef");
    int fd = open(at("v"), O_RDWR | O_APPEND);
    struct iovec v = {"XY", 2};
    /* BUG-0238: Linux's overlayfs (a container's /tmp) ignores RWF_NOAPPEND
     * and appends, so on Linux that one check needs a plain file system */
    struct statfs sf;
    int overlay = statfs(at("v"), &sf) == 0 && sf.f_type == OVERLAYFS_MAGIC;
    long n = overlay ? -1 : pwritev2(fd, &v, 1, 1, RWF_NOAPPEND);
    if (overlay || (n < 0 && errno == EOPNOTSUPP)) {
        printf("alpinegaps: pwritev2-noappend skip (%s)\n", overlay ? "overlayfs ignores it" : "Linux before 6.9");
        int w = open(at("v"), O_WRONLY); /* the same bytes, for what follows */
        pwritev(w, &v, 1, 1);
        close(w);
    } else
        check("pwritev2-noappend", n == 2);
    v = (struct iovec){"Z", 1};
    check("pwritev2-append", pwritev2(fd, &v, 1, 0, RWF_APPEND) == 1);
    char b[16] = {0};
    v = (struct iovec){b, sizeof b};
    lseek(fd, 2, SEEK_SET);
    check("preadv2-position", preadv2(fd, &v, 1, -1, 0) == 5 && memcmp(b, "YdefZ", 5) == 0 && lseek(fd, 0, SEEK_CUR) == 7);
    int p[2];
    pipe(p);
    errno = 0;
    check("readahead", readahead(fd, 0, 4096) == 0 && readahead(p[0], 0, 10) < 0 && errno == EINVAL);
    close(fd), close(p[0]), close(p[1]);
}

/* shm_ids is IPC_STAT's uid and cuid of id, or -1 and -1. */
static void shm_ids(int id, long *uid, long *cuid) {
    struct shmid_ds ds;
    *uid = *cuid = -1;
    if (shmctl(id, IPC_STAT, &ds) == 0)
        *uid = ds.shm_perm.uid, *cuid = ds.shm_perm.cuid;
}

static int seg;
static char me[16]; /* the uid as text: what podman's namespace maps root to */
static int sysv_child(void) {
    long uid, cuid;
    shm_ids(seg, &uid, &cuid);
    return uid == 0 && cuid == 0 ? 0 : 8;
}

/* deep_child is root in podman's namespace: keep-id's namespace names the
 * user as outside, then bubblewrap's maps it to itself. */
static int deep_child(void) {
    char m1[40], m2[40];
    snprintf(m1, sizeof m1, "%s 0 1\n", me);
    snprintf(m2, sizeof m2, "%s %s 1\n", me, me);
    if (unshare(CLONE_NEWUSER) != 0 || put("/proc/self/uid_map", m1) != 0 ||
        put("/proc/self/setgroups", "deny") != 0 || put("/proc/self/gid_map", m1) != 0)
        return 9;
    if (getuid() != (uid_t)atoi(me) || unshare(CLONE_NEWUSER) != 0 || put("/proc/self/uid_map", m2) != 0 ||
        put("/proc/self/setgroups", "deny") != 0 || put("/proc/self/gid_map", m2) != 0)
        return 10;
    struct stat st;
    return getuid() == (uid_t)atoi(me) && put(at("deep"), "x") == 0 && stat(at("deep"), &st) == 0 &&
                   st.st_uid == (uid_t)atoi(me)
               ? 0
               : 11;
}

static int read_line(const char *path, char *b, int n) {
    int fd = open(path, O_RDONLY);
    if (fd < 0)
        return -1;
    int k = read(fd, b, n - 1);
    close(fd);
    b[k > 0 ? k : 0] = 0;
    return k;
}

int main(int argc, char **argv) {
    snprintf(dir, sizeof dir, "%s", argc > 1 ? argv[1] : "/tmp/alpinegaps");
    if (getuid() == 0 && (setgid(1000) != 0 || setuid(1000) != 0)) {
        printf("alpinegaps: FAIL (could not become 1000)\n");
        return 1;
    }
    if (mkdir(dir, 0755) != 0 && errno != EEXIST) {
        printf("alpinegaps: FAIL (mkdir %s: %s)\n", dir, strerror(errno));
        return 1;
    }
    openat2_cases();
    check("mount_setattr", in_ns(CLONE_NEWNS, mount_setattr_child));
    file_cases();
    seg = shmget(IPC_PRIVATE, 4096, IPC_CREAT | 0600);
    long uid, cuid;
    shm_ids(seg, &uid, &cuid);
    check("sysv-ids", uid == (long)getuid() && cuid == (long)getuid());
    check("sysv-ids-in-userns", in_ns(0, sysv_child));
    shmctl(seg, IPC_RMID, NULL);
    snprintf(me, sizeof me, "%u", (unsigned)getuid());
    check("userns-three-deep", getuid() == getgid() && in_ns(0, deep_child)); /* one id for both maps */
    char a[64], b[64];
    check("boot-id", read_line("/proc/sys/kernel/random/boot_id", a, sizeof a) == 37 &&
                         read_line("/proc/sys/kernel/random/boot_id", b, sizeof b) == 37 && strcmp(a, b) == 0 && a[14] == '4');
    check("core-cpus", read_line("/sys/devices/system/cpu/cpu0/topology/core_cpus_list", a, sizeof a) > 0 && a[0] == '0');
    printf("alpinegaps: %s\n", failures ? "FAIL" : "ok");
    return failures != 0;
}
