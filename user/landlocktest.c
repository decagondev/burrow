/* landlocktest.c - Landlock (W38-S03): the ABI version, what the three
 * calls refuse, a read-only tree with one writable directory (reads,
 * writes, creating, removing and listing beneath each), EXECUTE,
 * TRUNCATE, REFER across directories, two layers, a child inheriting its
 * parent's domain through fork and execve; then, as the kernel's ABI
 * allows, TCP bind and connect (4), IOCTL_DEV (5), and the signal and
 * abstract socket scopes (6); with a second argument, Linux's own
 * samples/landlock/sandboxer (tests/landlock) running this program to write
 * inside and outside its LL_FS_RW. Each case runs in a child, which
 * restricts itself. Usage: landlocktest <dir> [sandboxer] (<dir> an empty,
 * writable directory it may fill). Prints "landlocktest: <case> ok|FAIL|skipped (abi N)", then
 * "landlocktest: ok" or "landlocktest: FAIL". On the host's Linux and on
 * Burrow. Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S03). */
#define _GNU_SOURCE
#include <arpa/inet.h>
#include <errno.h>
#include <fcntl.h>
#include <linux/landlock.h>
#include <netinet/in.h>
#include <signal.h>
#include <stddef.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/prctl.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <sys/un.h>
#include <sys/wait.h>
#include <termios.h>
#include <unistd.h>

#ifndef LANDLOCK_ACCESS_FS_IOCTL_DEV
#define LANDLOCK_ACCESS_FS_IOCTL_DEV (1ULL << 15)
#endif
#ifndef LANDLOCK_SCOPE_ABSTRACT_UNIX_SOCKET
#define LANDLOCK_SCOPE_ABSTRACT_UNIX_SOCKET (1ULL << 0)
#define LANDLOCK_SCOPE_SIGNAL (1ULL << 1)
#endif

static int failures, abi;
static const char *dir;

static void say(const char *name, const char *res) {
    printf("landlocktest: %s %s\n", name, res);
}

static void check(const char *name, int ok) {
    say(name, ok ? "ok" : "FAIL");
    failures += !ok;
}

#define NEED(x) do { if (!(x)) return __LINE__; } while (0)

struct attr { __u64 fs, net, scoped; };

static int create(__u64 fs, __u64 net, __u64 scoped) {
    struct attr a = {fs, net, scoped};
    return syscall(SYS_landlock_create_ruleset, &a, sizeof a, 0);
}

static int add_path(int rs, const char *path, __u64 rights) {
    struct landlock_path_beneath_attr pb = {.allowed_access = rights};
    pb.parent_fd = open(path, O_PATH | O_CLOEXEC);
    if (pb.parent_fd < 0)
        return -1;
    int r = syscall(SYS_landlock_add_rule, rs, LANDLOCK_RULE_PATH_BENEATH, &pb, 0);
    close(pb.parent_fd);
    return r;
}

static int add_port(int rs, __u64 port, __u64 rights) {
    struct { __u64 allowed, port; } np = {rights, port};
    return syscall(SYS_landlock_add_rule, rs, 2 /* LANDLOCK_RULE_NET_PORT */, &np, 0);
}

static int restrict_self(int rs) {
    int r = prctl(PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0) || syscall(SYS_landlock_restrict_self, rs, 0);
    close(rs);
    return r;
}

static char rw[4096], ro[4096], other[4096];

static int touch(const char *d, const char *name) {
    char p[4096];
    snprintf(p, sizeof p, "%s/%s", d, name);
    int fd = open(p, O_WRONLY | O_CREAT | O_TRUNC, 0644);
    if (fd >= 0)
        close(fd);
    return fd >= 0;
}

static int at(const char *d, const char *name, char *p) {
    snprintf(p, 4096, "%s/%s", d, name);
    return 0;
}

#define FS_RW (LANDLOCK_ACCESS_FS_READ_FILE | LANDLOCK_ACCESS_FS_WRITE_FILE | LANDLOCK_ACCESS_FS_READ_DIR | \
               LANDLOCK_ACCESS_FS_MAKE_REG | LANDLOCK_ACCESS_FS_MAKE_DIR | LANDLOCK_ACCESS_FS_REMOVE_FILE | \
               LANDLOCK_ACCESS_FS_REMOVE_DIR)
#define FS_RO (LANDLOCK_ACCESS_FS_READ_FILE | LANDLOCK_ACCESS_FS_READ_DIR)

static int refusals(void) {
    NEED(create(0, 0, 0) == -1 && errno == ENOMSG);
    NEED(create(1ULL << 40, 0, 0) == -1 && errno == EINVAL);
    int rs = create(LANDLOCK_ACCESS_FS_READ_FILE, 0, 0);
    NEED(rs >= 0 && (fcntl(rs, F_GETFD) & FD_CLOEXEC));
    NEED(add_path(rs, "/", LANDLOCK_ACCESS_FS_WRITE_FILE) == -1 && errno == EINVAL); /* not handled */
    NEED(add_path(rs, "/", 0) == -1 && errno == ENOMSG);
    struct landlock_path_beneath_attr pb = {LANDLOCK_ACCESS_FS_READ_FILE, 0};
    NEED(syscall(SYS_landlock_add_rule, 1, LANDLOCK_RULE_PATH_BENEATH, &pb, 0) == -1 && errno == EBADFD);
    NEED(syscall(SYS_landlock_add_rule, rs, LANDLOCK_RULE_PATH_BENEATH, &pb, 1) == -1 && errno == EINVAL);
    NEED(geteuid() != 0 || setuid(1000) == 0); /* root drops to a user; a user already is one */
    NEED(syscall(SYS_landlock_restrict_self, rs, 0) == -1 && errno == EPERM); /* no no_new_privs */
    return 0;
}

static int tree(void) {
    char p[4096];
    int rs = create(FS_RW, 0, 0);
    NEED(rs >= 0 && add_path(rs, "/", FS_RO) == 0 && add_path(rs, rw, FS_RW) == 0);
    NEED(restrict_self(rs) == 0);
    NEED(open("/etc/passwd", O_RDONLY) >= 0);
    NEED(touch(rw, "new") && mkdir(at(rw, "sub", p) ? "" : p, 0755) == 0);
    NEED(!touch(other, "new") && errno == EACCES);
    at(other, "old", p);
    NEED(open(p, O_RDONLY) >= 0 && open(p, O_WRONLY) == -1 && errno == EACCES);
    NEED(unlink(p) == -1 && errno == EACCES);
    NEED(mkdir(at(other, "d", p) ? "" : p, 0755) == -1 && errno == EACCES);
    NEED(open(other, O_RDONLY | O_DIRECTORY) >= 0); /* READ_DIR beneath / */
    NEED(unlink(at(rw, "new", p) ? "" : p) == 0);
    return 0;
}

/* copy_self puts a copy of this program at dst, mode 0755 */
static int copy_self(const char *dst) {
    char buf[65536];
    int in = open("/proc/self/exe", O_RDONLY), out = open(dst, O_WRONLY | O_CREAT | O_TRUNC, 0755);
    ssize_t n;
    while (in >= 0 && out >= 0 && (n = read(in, buf, sizeof buf)) > 0)
        if (write(out, buf, n) != n)
            return 0;
    return in >= 0 && out >= 0 && close(out) == 0 && close(in) == 0;
}

static int execute(void) {
    char p[4096], self[4096];
    at(other, "prog", p);
    ssize_t n = readlink("/proc/self/exe", self, sizeof self - 1);
    NEED(n > 0 && copy_self(p));
    self[n] = 0;
    int rs = create(LANDLOCK_ACCESS_FS_EXECUTE, 0, 0);
    NEED(rs >= 0 && add_path(rs, self, LANDLOCK_ACCESS_FS_EXECUTE) == 0 && restrict_self(rs) == 0);
    execl(p, "prog", "--noop", (char *)NULL);
    NEED(errno == EACCES);
    execl(self, "landlocktest", "--noop", (char *)NULL); /* allowed: exits 0 */
    return __LINE__;
}

static int truncate_right(void) {
    char p[4096];
    at(other, "old", p);
    int rs = create(LANDLOCK_ACCESS_FS_TRUNCATE | LANDLOCK_ACCESS_FS_WRITE_FILE, 0, 0);
    NEED(rs >= 0 && add_path(rs, "/", LANDLOCK_ACCESS_FS_WRITE_FILE) == 0 && restrict_self(rs) == 0);
    int fd = open(p, O_WRONLY);
    NEED(fd >= 0 && write(fd, "x", 1) == 1);
    NEED(ftruncate(fd, 0) == -1 && errno == EACCES); /* decided at open */
    NEED(truncate(p, 0) == -1 && errno == EACCES);
    NEED(open(p, O_WRONLY | O_TRUNC) == -1 && errno == EACCES);
    return 0;
}

static int refer(void) {
    char a[4096], b[4096], c[4096];
    at(rw, "r1", a);
    at(other, "r1", b);
    at(rw, "r2", c);
    NEED(touch(rw, "r1"));
    int rs = create(FS_RW | LANDLOCK_ACCESS_FS_REFER, 0, 0);
    NEED(rs >= 0 && add_path(rs, "/", FS_RW) == 0 && restrict_self(rs) == 0);
    NEED(rename(a, b) == -1 && errno == EXDEV); /* no REFER anywhere */
    NEED(rename(a, c) == 0 && rename(c, a) == 0); /* the same directory needs none */
    NEED(link(a, b) == -1 && errno == EXDEV);
    return 0;
}

static int refer_granted(void) {
    char a[4096], b[4096];
    at(rw, "r3", a);
    at(other, "r3", b);
    NEED(touch(rw, "r3"));
    int rs = create(FS_RW | LANDLOCK_ACCESS_FS_REFER, 0, 0);
    NEED(rs >= 0 && add_path(rs, "/", FS_RW | LANDLOCK_ACCESS_FS_REFER) == 0 && restrict_self(rs) == 0);
    NEED(rename(a, b) == 0 && rename(b, a) == 0);
    return 0;
}

static int layers(void) {
    char p[4096];
    int rs = create(FS_RW, 0, 0);
    NEED(rs >= 0 && add_path(rs, "/", FS_RW) == 0 && restrict_self(rs) == 0);
    NEED(touch(other, "l1"));
    rs = create(LANDLOCK_ACCESS_FS_WRITE_FILE | LANDLOCK_ACCESS_FS_MAKE_REG, 0, 0);
    NEED(rs >= 0 && add_path(rs, rw, LANDLOCK_ACCESS_FS_WRITE_FILE | LANDLOCK_ACCESS_FS_MAKE_REG) == 0);
    NEED(restrict_self(rs) == 0);
    NEED(!touch(other, "l2") && errno == EACCES && touch(rw, "l2"));
    NEED(open(at(other, "l1", p) ? "" : p, O_RDONLY) >= 0);
    return 0;
}

static int inherit(void) {
    int rs = create(FS_RW, 0, 0);
    NEED(rs >= 0 && add_path(rs, "/", FS_RO) == 0 && restrict_self(rs) == 0);
    pid_t pid = fork();
    if (pid == 0) {
        if (touch(rw, "child"))
            _exit(1);
        execl("/proc/self/exe", "landlocktest", "--child-write", dir, (char *)NULL);
        _exit(2);
    }
    int st;
    NEED(waitpid(pid, &st, 0) == pid && WIFEXITED(st) && WEXITSTATUS(st) == 0);
    return 0;
}

static int tcp(void) {
    int rs = create(0, LANDLOCK_ACCESS_NET_BIND_TCP | LANDLOCK_ACCESS_NET_CONNECT_TCP, 0);
    NEED(rs >= 0 && add_port(rs, 47011, LANDLOCK_ACCESS_NET_BIND_TCP) == 0);
    NEED(add_port(rs, 70000, LANDLOCK_ACCESS_NET_BIND_TCP) == -1 && errno == EINVAL);
    NEED(restrict_self(rs) == 0);
    struct sockaddr_in a = {.sin_family = AF_INET, .sin_addr.s_addr = htonl(INADDR_LOOPBACK)};
    int s = socket(AF_INET, SOCK_STREAM, 0);
    a.sin_port = htons(47012);
    NEED(s >= 0 && bind(s, (void *)&a, sizeof a) == -1 && errno == EACCES);
    a.sin_port = htons(47011);
    NEED(bind(s, (void *)&a, sizeof a) == 0 && listen(s, 1) == 0);
    int c = socket(AF_INET, SOCK_STREAM, 0);
    NEED(connect(c, (void *)&a, sizeof a) == -1 && errno == EACCES);
    int u = socket(AF_INET, SOCK_DGRAM, 0); /* only TCP is handled */
    a.sin_port = htons(47013);
    NEED(u >= 0 && bind(u, (void *)&a, sizeof a) == 0);
    return 0;
}

static int ioctl_dev(void) {
    int rs = create(LANDLOCK_ACCESS_FS_IOCTL_DEV | LANDLOCK_ACCESS_FS_READ_FILE, 0, 0);
    NEED(rs >= 0 && add_path(rs, "/", LANDLOCK_ACCESS_FS_READ_FILE) == 0 && restrict_self(rs) == 0);
    int fd = open("/dev/null", O_RDONLY);
    struct termios t;
    NEED(fd >= 0 && ioctl(fd, TCGETS, &t) == -1 && errno == EACCES);
    NEED(ioctl(fd, FIOCLEX) == 0); /* always allowed */
    return 0;
}

static int scopes(void) {
    struct sockaddr_un a = {.sun_family = AF_UNIX};
    memcpy(a.sun_path, "\0landlocktest", 13);
    socklen_t len = offsetof(struct sockaddr_un, sun_path) + 13;
    int l = socket(AF_UNIX, SOCK_STREAM, 0);
    NEED(l >= 0 && bind(l, (void *)&a, len) == 0 && listen(l, 1) == 0);
    pid_t parent = getpid();
    int rs = create(0, 0, LANDLOCK_SCOPE_SIGNAL | LANDLOCK_SCOPE_ABSTRACT_UNIX_SOCKET);
    pid_t pid = fork();
    if (pid == 0) {
        if (rs < 0 || restrict_self(rs))
            _exit(3);
        int c = socket(AF_UNIX, SOCK_STREAM, 0);
        if (connect(c, (void *)&a, len) != -1 || errno != EPERM)
            _exit(4);
        if (kill(parent, 0) != -1 || errno != EPERM)
            _exit(5);
        if (kill(getpid(), 0) != 0)
            _exit(6);
        _exit(0);
    }
    int st;
    NEED(waitpid(pid, &st, 0) == pid && WIFEXITED(st));
    if (WEXITSTATUS(st))
        printf("landlocktest: scopes child exit %d\n", WEXITSTATUS(st));
    NEED(WEXITSTATUS(st) == 0);
    return 0;
}

static const char *sandboxer;

/* run_sandboxed runs this program under the sandboxer to write path: its exit status */
static int run_sandboxed(const char *path) {
    char rwenv[4200];
    snprintf(rwenv, sizeof rwenv, "LL_FS_RW=%s", rw);
    char *env[] = {"LL_FS_RO=/", rwenv, NULL};
    char self[4096]; /* the sandboxer's /proc/self/exe is its own */
    ssize_t n = readlink("/proc/self/exe", self, sizeof self - 1);
    if (n <= 0)
        return 97;
    self[n] = 0;
    pid_t pid = fork();
    if (pid == 0) {
        int null = open("/dev/null", O_WRONLY); /* its banner */
        dup2(null, 2);
        execle(sandboxer, "sandboxer", self, "--try-write", path, (char *)NULL, env);
        _exit(98);
    }
    int st;
    waitpid(pid, &st, 0);
    return WIFEXITED(st) ? WEXITSTATUS(st) : 99;
}

static int sandboxed(void) {
    char in[4096], out[4096];
    at(rw, "sb", in);
    at(other, "sb", out);
    int a = run_sandboxed(in), b = run_sandboxed(out);
    if (a || b != EACCES)
        printf("landlocktest: sandboxer inside %d, outside %d\n", a, b);
    NEED(a == 0 && b == EACCES);
    return 0;
}

static void in_child(const char *name, int need, int (*f)(void)) {
    if (abi < need) {
        char why[32];
        snprintf(why, sizeof why, "skipped (abi %d)", abi);
        say(name, why);
        return;
    }
    pid_t pid = fork();
    if (pid == 0) {
        int line = f();
        if (line)
            printf("landlocktest: %s failed at line %d (errno %d)\n", name, line, errno);
        _exit(line != 0);
    }
    int st;
    waitpid(pid, &st, 0);
    check(name, WIFEXITED(st) && WEXITSTATUS(st) == 0);
}

int main(int argc, char **argv) {
    if (argc > 1 && strcmp(argv[1], "--noop") == 0)
        return 0;
    if (argc > 2 && strcmp(argv[1], "--try-write") == 0) {
        int fd = open(argv[2], O_WRONLY | O_CREAT | O_TRUNC, 0644);
        return fd >= 0 ? 0 : errno == EACCES ? EACCES : 1;
    }
    if (argc > 2 && strcmp(argv[1], "--child-write") == 0) {
        snprintf(rw, sizeof rw, "%s/rw", argv[2]);
        return touch(rw, "exec-child") ? 1 : !(errno == EACCES);
    }
    if (argc < 2) {
        fprintf(stderr, "usage: landlocktest <dir>\n");
        return 2;
    }
    setvbuf(stdout, NULL, _IONBF, 0);
    dir = argv[1];
    snprintf(rw, sizeof rw, "%s/rw", dir);
    snprintf(ro, sizeof ro, "%s/ro", dir);
    snprintf(other, sizeof other, "%s/other", dir);
    mkdir(rw, 0777);
    mkdir(other, 0777);
    check("setup", touch(other, "old"));
    abi = syscall(SYS_landlock_create_ruleset, NULL, 0, LANDLOCK_CREATE_RULESET_VERSION);
    check("abi", abi >= 1);
    in_child("refusals", 1, refusals);
    in_child("tree", 1, tree);
    in_child("execute", 1, execute);
    in_child("truncate", 3, truncate_right);
    in_child("refer", 2, refer);
    in_child("refer-granted", 2, refer_granted);
    in_child("layers", 1, layers);
    in_child("inherit", 1, inherit);
    in_child("tcp", 4, tcp);
    in_child("ioctl-dev", 5, ioctl_dev);
    in_child("scopes", 6, scopes);
    sandboxer = argc > 2 ? argv[2] : NULL;
    if (sandboxer)
        in_child("sandboxer", 1, sandboxed);
    printf("landlocktest: %s\n", failures ? "FAIL" : "ok");
    return failures != 0;
}
