/* mounttest.c - mount(2), umount2(2) and chroot(2) (W39-S01), as root: a
 * tmpfs with mode=, a bind of a directory and of a file, a read-only
 * remount of a bind, noexec, nosuid and nodev binds, a recursive bind with
 * a submount, a busy unmount and MNT_DETACH, a proc mount,
 * /proc/self/mountinfo, chroot's "..", absolute links and getcwd, the cwd
 * and fchdir escapes Linux allows (a root that did not chdir in), and the
 * refusals for a user; since W41-S04 propagation: shared to shared both
 * ways, shared to slave and not back, private, unbindable refused and left
 * out of a recursive bind, a new namespace a peer and then a slave, and
 * mountinfo's shared:, master: and unbindable. Each case runs in a child. Usage: mounttest <dir>
 * (<dir> an empty directory it may fill, made when missing; on Linux run it as root
 * inside `unshare -m`, so the host's own mounts stay as they were). Prints
 * "mounttest: <case> ok|FAIL", then "mounttest: ok" or "mounttest: FAIL".
 * On the host's Linux and on Burrow.
 * Docs: docs/04-plan/waves/WAVE-39-jails.md (S01). */
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <sched.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mount.h>
#include <sys/stat.h>
#include <sys/wait.h>
#include <unistd.h>

static int failures;
static const char *dir;
static char self[512];

#define NEED(x) do { if (!(x)) { printf("mounttest: line %d: errno %d\n", __LINE__, errno); return 1; } } while (0)

static const char *at(const char *name) {
    static char buf[8][512];
    static int i;
    char *b = buf[i++ % 8];
    snprintf(b, 512, "%s/%s", dir, name);
    return b;
}

static int put(const char *path, const char *text, mode_t mode) {
    int fd = open(path, O_WRONLY | O_CREAT | O_TRUNC, mode);
    if (fd < 0) return -1;
    int n = write(fd, text, strlen(text));
    close(fd);
    return n == (int)strlen(text) ? 0 : -1;
}

static int has(const char *path, const char *text) {
    char b[256] = {0};
    int fd = open(path, O_RDONLY);
    if (fd < 0) return 0;
    int n = read(fd, b, sizeof b - 1);
    close(fd);
    return n >= 0 && strcmp(b, text) == 0;
}

/* copy copies the program itself to path with mode. */
static int copy(const char *path, mode_t mode) {
    int in = open(self, O_RDONLY), out = open(path, O_WRONLY | O_CREAT | O_TRUNC, 0700);
    char b[65536];
    int n;
    if (in < 0 || out < 0) return -1;
    while ((n = read(in, b, sizeof b)) > 0)
        if (write(out, b, n) != n) return -1;
    close(in);
    close(out);
    return chmod(path, mode);
}

/* runs runs path with argument arg as uid (or as is with uid -1); its exit status, or 255 */
static int runs(const char *path, const char *arg, int uid) {
    pid_t pid = fork();
    if (pid == 0) {
        if (uid >= 0 && setresuid(uid, uid, uid) != 0) _exit(254);
        execl(path, path, arg, (char *)0);
        _exit(errno == EACCES ? 253 : 252);
    }
    int st;
    waitpid(pid, &st, 0);
    return WIFEXITED(st) ? WEXITSTATUS(st) : 255;
}

static int c_tmpfs(void) {
    struct stat st;
    NEED(mkdir(at("t"), 0755) == 0);
    NEED(mount("none", at("t"), "tmpfs", 0, "mode=0750") == 0);
    NEED(stat(at("t"), &st) == 0 && (st.st_mode & 07777) == 0750);
    NEED(put(at("t/f"), "in tmpfs", 0644) == 0 && has(at("t/f"), "in tmpfs"));
    NEED(umount(at("t")) == 0);
    NEED(access(at("t/f"), F_OK) != 0 && errno == ENOENT);
    NEED(mount("none", at("t"), "no-such-fs", 0, 0) != 0 && errno == ENODEV);
    NEED(mount("none", at("missing"), "tmpfs", 0, 0) != 0 && errno == ENOENT);
    NEED(umount(at("t")) != 0 && errno == EINVAL);
    return 0;
}

static int c_bind(void) {
    NEED(mkdir(at("a"), 0755) == 0 && mkdir(at("b"), 0755) == 0);
    NEED(put(at("a/file"), "A", 0644) == 0 && put(at("lone"), "", 0644) == 0);
    NEED(mount(at("a"), at("b"), 0, MS_BIND, 0) == 0);
    NEED(has(at("b/file"), "A"));
    NEED(put(at("b/new"), "N", 0644) == 0 && has(at("a/new"), "N"));
    NEED(mount(at("a/file"), at("lone"), 0, MS_BIND, 0) == 0 && has(at("lone"), "A"));
    NEED(mount(at("a/file"), at("b"), 0, MS_BIND, 0) != 0 && errno == ENOTDIR);
    NEED(umount(at("lone")) == 0);
    NEED(has(at("lone"), ""));
    return 0;
}

static int c_readonly(void) {
    NEED(mount(0, at("b"), 0, MS_REMOUNT | MS_BIND | MS_RDONLY, 0) == 0);
    NEED(open(at("b/file"), O_WRONLY) < 0 && errno == EROFS);
    NEED(mkdir(at("b/d"), 0755) != 0 && errno == EROFS);
    NEED(unlink(at("b/new")) != 0 && errno == EROFS);
    NEED(chmod(at("b/file"), 0600) != 0 && errno == EROFS);
    NEED(has(at("b/file"), "A"));
    NEED(put(at("a/file"), "A2", 0644) == 0 && has(at("b/file"), "A2")); /* the source stays writable */
    return 0;
}

static int c_mountinfo(void) {
    char line[1024], want[600];
    int found = 0;
    FILE *f = fopen("/proc/self/mountinfo", "r");
    NEED(f != 0);
    snprintf(want, sizeof want, " %s ", at("b"));
    while (fgets(line, sizeof line, f))
        if (strstr(line, want) && (strstr(line, " ro,") || strstr(line, " ro ")) && strstr(line, " - "))
            found = 1;
    fclose(f);
    NEED(found);
    NEED(umount(at("b")) == 0);
    return 0;
}

static int c_noexec(void) {
    NEED(mkdir(at("x"), 0755) == 0 && mkdir(at("xb"), 0755) == 0);
    NEED(copy(at("x/prog"), 04755) == 0);
    NEED(runs(at("x/prog"), "--exit", -1) == 7);
    NEED(mount(at("x"), at("xb"), 0, MS_BIND, 0) == 0);
    NEED(mount(0, at("xb"), 0, MS_REMOUNT | MS_BIND | MS_NOEXEC, 0) == 0);
    NEED(runs(at("xb/prog"), "--exit", -1) == 253);
    NEED(runs(at("x/prog"), "--euid", 1000) == 0); /* set-user-id root: euid 0 */
    NEED(mount(0, at("xb"), 0, MS_REMOUNT | MS_BIND | MS_NOSUID, 0) == 0);
    NEED(runs(at("xb/prog"), "--euid", 1000) == 1); /* nosuid: the bit ignored */
    NEED(umount(at("xb")) == 0);
    return 0;
}

static int c_nodev(void) {
    int fd;
    NEED(mkdir(at("dev"), 0755) == 0);
    NEED(mount("/dev", at("dev"), 0, MS_BIND, 0) == 0);
    NEED((fd = open(at("dev/null"), O_WRONLY)) >= 0);
    close(fd);
    NEED(mount(0, at("dev"), 0, MS_REMOUNT | MS_BIND | MS_NODEV, 0) == 0);
    NEED(open(at("dev/null"), O_WRONLY) < 0 && errno == EACCES);
    NEED(umount(at("dev")) == 0);
    return 0;
}

static int c_recursive(void) {
    NEED(mkdir(at("a/sub"), 0755) == 0 && mkdir(at("r"), 0755) == 0 && mkdir(at("p"), 0755) == 0);
    NEED(mount("none", at("a/sub"), "tmpfs", 0, 0) == 0 && put(at("a/sub/deep"), "D", 0644) == 0);
    NEED(mount(at("a"), at("p"), 0, MS_BIND, 0) == 0);
    NEED(access(at("p/sub/deep"), F_OK) != 0); /* a plain bind leaves the submount behind */
    NEED(umount(at("p")) == 0);
    NEED(mount(at("a"), at("r"), 0, MS_BIND | MS_REC, 0) == 0 && has(at("r/sub/deep"), "D"));
    NEED(umount(at("r")) != 0 && errno == EBUSY);
    NEED(umount2(at("r"), MNT_DETACH) == 0 && access(at("r/sub/deep"), F_OK) != 0);
    NEED(has(at("a/sub/deep"), "D"));
    return 0;
}

static int c_detach(void) {
    char b[8] = {0};
    int fd;
    NEED(umount(at("a/sub")) == 0 && mount("none", at("a/sub"), "tmpfs", 0, 0) == 0);
    NEED(put(at("a/sub/held"), "H", 0644) == 0 && (fd = open(at("a/sub/held"), O_RDONLY)) >= 0);
    NEED(umount(at("a/sub")) != 0 && errno == EBUSY);
    NEED(umount2(at("a/sub"), MNT_DETACH) == 0);
    NEED(access(at("a/sub/held"), F_OK) != 0);
    NEED(read(fd, b, sizeof b) == 1 && b[0] == 'H'); /* the open file keeps working */
    close(fd);
    return 0;
}

static int c_proc(void) {
    NEED(mount("proc", at("p"), "proc", 0, 0) == 0);
    char path[600];
    snprintf(path, sizeof path, "%s/%d/stat", at("p"), getpid());
    NEED(access(path, R_OK) == 0);
    NEED(umount(at("p")) == 0);
    return 0;
}

static int c_chroot(void) {
    char cwd[512];
    struct stat st;
    NEED(mkdir(at("c"), 0755) == 0 && mkdir(at("c/etc"), 0755) == 0 && mkdir(at("c/in"), 0755) == 0);
    NEED(put(at("c/etc/inside"), "I", 0644) == 0 && put(at("outside"), "O", 0644) == 0);
    NEED(symlink("/etc/inside", at("c/abs")) == 0 && symlink("../../../../etc/inside", at("c/in/up")) == 0);
    int out = open(dir, O_RDONLY | O_DIRECTORY);
    NEED(out >= 0 && chdir(dir) == 0);
    NEED(chroot(at("c")) == 0);
    NEED(getcwd(cwd, sizeof cwd) == 0 || strncmp(cwd, "(unreachable)", 13) == 0); /* the cwd left outside */
    NEED(stat("outside", &st) == 0); /* ...still reaches the tree, as on Linux */
    NEED(chdir("/") == 0 && getcwd(cwd, sizeof cwd) && strcmp(cwd, "/") == 0);
    NEED(has("/../../../etc/inside", "I") && has("/abs", "I") && has("/in/up", "I"));
    NEED(stat("/outside", &st) != 0 && errno == ENOENT);
    NEED(chdir("/in") == 0 && getcwd(cwd, sizeof cwd) && strcmp(cwd, "/in") == 0);
    NEED(fchdir(out) == 0 && stat("outside", &st) == 0); /* fchdir to a descriptor from outside: out, as Linux */
    return 0;
}

static int c_user(void) {
    NEED(setresuid(1000, 1000, 1000) == 0);
    NEED(mount("none", at("t"), "tmpfs", 0, 0) != 0 && errno == EPERM);
    NEED(umount(at("a")) != 0 && errno == EPERM);
    NEED(chroot(at("c")) != 0 && errno == EPERM);
    return 0;
}

/* W41-S04: propagation. s is a shared tmpfs with x y z w q n m k, p its
 * bind (a peer). */
static int is_mount(const char *path) { /* a marker file the mount brings */
    char f[600];
    snprintf(f, sizeof f, "%s/.mark", path);
    return access(f, F_OK) == 0;
}

static int mark(const char *path) {
    char f[600];
    if (mount("none", path, "tmpfs", 0, 0) != 0) return -1;
    snprintf(f, sizeof f, "%s/.mark", path);
    return put(f, "M", 0644);
}

/* info says whether mountinfo's line for path has field (" shared:" ..). */
static int info(const char *path, const char *field) {
    char line[1024], want[600];
    int found = 0;
    FILE *f = fopen("/proc/self/mountinfo", "r");
    if (!f) return 0;
    snprintf(want, sizeof want, " %s ", path);
    while (fgets(line, sizeof line, f)) {
        char *dash = strstr(line, " - ");
        if (strstr(line, want) && dash && strstr(line, field) && strstr(line, field) < dash) found = 1;
    }
    fclose(f);
    return found;
}

static int c_shared(void) {
    const char *dirs[] = {"x", "y", "z", "w", "q", "n", "m", "k"};
    NEED(mkdir(at("s"), 0755) == 0 && mkdir(at("sp"), 0755) == 0);
    NEED(mount("none", at("s"), "tmpfs", 0, 0) == 0);
    for (unsigned i = 0; i < sizeof dirs / sizeof dirs[0]; i++) {
        char d[600];
        snprintf(d, sizeof d, "%s/%s", at("s"), dirs[i]);
        NEED(mkdir(d, 0755) == 0);
    }
    NEED(mount(0, at("s"), 0, MS_SHARED, 0) == 0 && info(at("s"), " shared:"));
    NEED(mount(at("s"), at("sp"), 0, MS_BIND, 0) == 0 && info(at("sp"), " shared:"));
    NEED(mark(at("s/x")) == 0 && is_mount(at("sp/x"))); /* shared to its peer */
    NEED(mark(at("sp/y")) == 0 && is_mount(at("s/y"))); /* and back */
    NEED(umount(at("s/x")) == 0 && !is_mount(at("sp/x"))); /* an unmount too */
    NEED(mount(0, at("s"), 0, MS_SHARED | MS_SLAVE, 0) != 0 && errno == EINVAL);
    return 0;
}

static int c_slave(void) {
    NEED(mkdir(at("sv"), 0755) == 0);
    NEED(mount(at("s"), at("sv"), 0, MS_BIND, 0) == 0);
    NEED(mount(0, at("sv"), 0, MS_SLAVE, 0) == 0 && info(at("sv"), " master:") && !info(at("sv"), " shared:"));
    NEED(mark(at("s/z")) == 0 && is_mount(at("sv/z"))); /* shared to slave */
    NEED(mark(at("sv/w")) == 0 && !is_mount(at("s/w")) && !is_mount(at("sp/w"))); /* not back */
    NEED(mount(0, at("sv"), 0, MS_PRIVATE, 0) == 0 && !info(at("sv"), " master:"));
    NEED(mark(at("s/q")) == 0 && !is_mount(at("sv/q"))); /* private: nothing */
    return 0;
}

static int c_unbindable(void) {
    NEED(mkdir(at("ub"), 0755) == 0 && mkdir(at("ub2"), 0755) == 0 && mkdir(at("ubr"), 0755) == 0);
    NEED(mount("none", at("ub"), "tmpfs", 0, 0) == 0 && mkdir(at("ub/in"), 0755) == 0);
    NEED(mark(at("ub/in")) == 0);
    NEED(mount(0, at("ub/in"), 0, MS_UNBINDABLE, 0) == 0 && info(at("ub/in"), " unbindable"));
    NEED(mount(at("ub/in"), at("ub2"), 0, MS_BIND, 0) != 0 && errno == EINVAL);
    NEED(mount(at("ub"), at("ubr"), 0, MS_BIND | MS_REC, 0) == 0);
    NEED(access(at("ubr/in"), F_OK) == 0 && !is_mount(at("ubr/in"))); /* left out of a recursive bind */
    return 0;
}

/* c_unshare: a child's new namespace is a peer of this one's shared mounts
 * (its mount comes back here), and after --make-rslave a slave. */
static int c_unshare(void) {
    int go[2], done[2];
    char c;
    NEED(pipe(go) == 0 && pipe(done) == 0);
    pid_t pid = fork();
    if (pid == 0) {
        if (unshare(CLONE_NEWNS) != 0 || mark(at("s/n")) != 0) _exit(1);
        if (mount(0, "/", 0, MS_REC | MS_SLAVE, 0) != 0) _exit(2);
        if (write(done[1], "1", 1) != 1 || read(go[0], &c, 1) != 1) _exit(3);
        if (!is_mount(at("s/m"))) _exit(4); /* a slave receives */
        if (mark(at("s/k")) != 0) _exit(5);
        if (write(done[1], "2", 1) != 1 || read(go[0], &c, 1) != 1) _exit(6);
        _exit(0);
    }
    NEED(read(done[0], &c, 1) == 1);
    NEED(is_mount(at("s/n")) && is_mount(at("sp/n"))); /* the child's mount reached this namespace */
    NEED(mark(at("s/m")) == 0 && write(go[1], "1", 1) == 1);
    NEED(read(done[0], &c, 1) == 1);
    NEED(!is_mount(at("s/k"))); /* the slave's own mount did not come back */
    NEED(write(go[1], "2", 1) == 1);
    int st;
    NEED(waitpid(pid, &st, 0) == pid && WIFEXITED(st) && WEXITSTATUS(st) == 0);
    return 0;
}

static void run(const char *name, int (*fn)(void)) {
    fflush(stdout);
    pid_t pid = fork();
    if (pid == 0) _exit(fn());
    int st;
    waitpid(pid, &st, 0);
    int line = WIFEXITED(st) ? WEXITSTATUS(st) : -1;
    printf("mounttest: %s %s\n", name, line == 0 ? "ok" : "FAIL");
    failures += line != 0;
}

int main(int argc, char **argv) {
    if (argc > 1 && strcmp(argv[1], "--exit") == 0) return 7;
    if (argc > 1 && strcmp(argv[1], "--euid") == 0) return geteuid() != 0;
    if (argc != 2) {
        fprintf(stderr, "usage: mounttest <dir>\n");
        return 2;
    }
    dir = argv[1];
    if (mkdir(dir, 0755) != 0 && errno != EEXIST) return 2; /* made when missing */
    ssize_t n = readlink("/proc/self/exe", self, sizeof self - 1);
    if (n <= 0) return 2;
    self[n] = 0;
    run("tmpfs", c_tmpfs); /* the cases build on each other's directories, in order */
    run("bind", c_bind);
    run("readonly", c_readonly);
    run("mountinfo", c_mountinfo);
    run("noexec-nosuid", c_noexec);
    run("nodev", c_nodev);
    run("recursive", c_recursive);
    run("detach", c_detach);
    run("proc", c_proc);
    run("chroot", c_chroot);
    run("user", c_user);
    run("shared", c_shared); /* W41-S04 */
    run("slave", c_slave);
    run("unbindable", c_unbindable);
    run("unshare", c_unshare);
    printf("mounttest: %s\n", failures ? "FAIL" : "ok");
    return failures != 0;
}
