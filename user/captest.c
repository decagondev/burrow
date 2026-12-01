/* captest.c - capabilities and no_new_privs (W38-S01): what each set
 * holds for root and after setuid, a dropped capability losing exactly its
 * power, PR_SET_KEEPCAPS, ambient capabilities kept across execve by a
 * user, the bounding set bounding root's next program, SECBIT_NOROOT,
 * securebits locks, no_new_privs against a set-user-id copy of this
 * program, and /proc/self/status's lines. Each case runs in a child, which
 * gives up root as it pleases; programs it runs are this one again with
 * --child <case>. Usage: captest <dir> (a directory without nosuid for the
 * set-user-id copy). Prints "captest: <case> ok|FAIL", then "captest: ok"
 * or "captest: FAIL". Runs as root, on the host's Linux and on Burrow.
 * Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S01). */
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <linux/capability.h>
#include <linux/securebits.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/prctl.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <sys/wait.h>
#include <unistd.h>

#define LAST 40 /* CAP_CHECKPOINT_RESTORE */
#define ALL ((1ULL << (LAST + 1)) - 1)
#define BIT(c) (1ULL << (c))

static int failures;
static const char *dir, *secret;

static void check(const char *name, int ok) {
    printf("captest: %s %s\n", name, ok ? "ok" : "FAIL");
    failures += !ok;
}

/* each case returns 0, or the line that went wrong */
#define NEED(x) do { if (!(x)) return __LINE__; } while (0)

struct sets { unsigned long long eff, perm, inh; };

static int get(struct sets *s) {
    struct __user_cap_header_struct h = {_LINUX_CAPABILITY_VERSION_3, 0};
    struct __user_cap_data_struct d[2];
    if (syscall(SYS_capget, &h, d))
        return -1;
    s->eff = d[0].effective | (unsigned long long)d[1].effective << 32;
    s->perm = d[0].permitted | (unsigned long long)d[1].permitted << 32;
    s->inh = d[0].inheritable | (unsigned long long)d[1].inheritable << 32;
    return 0;
}

static int set(unsigned long long eff, unsigned long long perm, unsigned long long inh) {
    struct __user_cap_header_struct h = {_LINUX_CAPABILITY_VERSION_3, 0};
    struct __user_cap_data_struct d[2] = {
        {(unsigned)eff, (unsigned)perm, (unsigned)inh},
        {(unsigned)(eff >> 32), (unsigned)(perm >> 32), (unsigned)(inh >> 32)}};
    return syscall(SYS_capset, &h, d);
}

static int can_read(const char *path) {
    int fd = open(path, O_RDONLY);
    if (fd >= 0)
        close(fd);
    return fd >= 0;
}

static int self_exec(const char *what) {
    execl("/proc/self/exe", "captest", "--child", what, dir, (char *)NULL);
    return __LINE__;
}

static int root_sets(void) {
    struct sets s;
    NEED(get(&s) == 0 && s.eff == ALL && s.perm == ALL && s.inh == 0);
    NEED(prctl(PR_CAPBSET_READ, CAP_SYS_BOOT) == 1);
    NEED(prctl(PR_CAPBSET_READ, LAST + 1) == -1 && errno == EINVAL);
    NEED(prctl(PR_GET_NO_NEW_PRIVS, 0, 0, 0, 0) == 0 && prctl(PR_GET_KEEPCAPS) == 0);
    /* W41-S01: asking the version alone (no data) answers 0 and writes it, as
     * podman's capability library asks; with data, an unknown version is EINVAL */
    struct __user_cap_header_struct h = {0, 0};
    NEED(syscall(SYS_capget, &h, NULL) == 0 && h.version == _LINUX_CAPABILITY_VERSION_3);
    struct __user_cap_data_struct d[2];
    h.version = 0x1234;
    NEED(syscall(SYS_capget, &h, d) == -1 && errno == EINVAL && h.version == _LINUX_CAPABILITY_VERSION_3);
    return 0;
}

static int drop_one(void) {
    NEED(set(ALL & ~BIT(CAP_DAC_OVERRIDE) & ~BIT(CAP_DAC_READ_SEARCH), ALL, 0) == 0);
    NEED(!can_read(secret) && errno == EACCES);
    NEED(set(ALL, ALL, 0) == 0 && can_read(secret)); /* still permitted: back */
    NEED(set(ALL & ~BIT(CAP_DAC_OVERRIDE), ALL & ~BIT(CAP_DAC_OVERRIDE), 0) == 0);
    NEED(set(ALL, ALL, 0) == -1 && errno == EPERM); /* gone from permitted: for good */
    NEED(set(ALL & ~BIT(CAP_DAC_OVERRIDE), ALL & ~BIT(CAP_DAC_OVERRIDE), 0) == 0);
    NEED(set(BIT(CAP_KILL), BIT(CAP_CHOWN), 0) == -1 && errno == EPERM); /* effective outside permitted */
    return 0;
}

static int setuid_drops(void) {
    struct sets s;
    NEED(setuid(1000) == 0 && get(&s) == 0 && s.eff == 0 && s.perm == 0);
    NEED(!can_read(secret) && set(0, BIT(CAP_KILL), 0) == -1 && errno == EPERM);
    return 0;
}

static int keepcaps(void) {
    struct sets s;
    NEED(prctl(PR_SET_KEEPCAPS, 2) == -1 && errno == EINVAL);
    NEED(prctl(PR_SET_KEEPCAPS, 1) == 0 && prctl(PR_GET_KEEPCAPS) == 1);
    NEED(setuid(1000) == 0 && get(&s) == 0 && s.perm == ALL && s.eff == 0);
    NEED(!can_read(secret));
    NEED(set(BIT(CAP_DAC_READ_SEARCH), BIT(CAP_DAC_READ_SEARCH), 0) == 0 && can_read(secret));
    return 0;
}

static int fsuid(void) {
    struct sets s;
    NEED(seteuid(1000) == 0 && get(&s) == 0 && s.eff == 0 && s.perm == ALL);
    NEED(seteuid(0) == 0 && get(&s) == 0 && s.eff == ALL);
    return 0;
}

static int ambient(void) {
    unsigned long long c = BIT(CAP_DAC_READ_SEARCH);
    NEED(prctl(PR_CAP_AMBIENT, PR_CAP_AMBIENT_RAISE, CAP_DAC_READ_SEARCH, 0, 0) == -1 && errno == EPERM);
    NEED(prctl(PR_SET_KEEPCAPS, 1) == 0 && setuid(1000) == 0);
    NEED(set(c, c, c) == 0);
    NEED(prctl(PR_CAP_AMBIENT, PR_CAP_AMBIENT_RAISE, CAP_DAC_READ_SEARCH, 0, 0) == 0);
    NEED(prctl(PR_CAP_AMBIENT, PR_CAP_AMBIENT_IS_SET, CAP_DAC_READ_SEARCH, 0, 0) == 1);
    NEED(prctl(PR_CAP_AMBIENT, 9, 0, 0, 0) == -1 && errno == EINVAL);
    return self_exec("ambient");
}

static int child_ambient(void) {
    struct sets s;
    unsigned long long c = BIT(CAP_DAC_READ_SEARCH);
    NEED(getuid() == 1000 && get(&s) == 0 && s.eff == c && s.perm == c && s.inh == c);
    NEED(can_read(secret));
    return 0;
}

static int bounding(void) {
    NEED(prctl(PR_CAPBSET_DROP, CAP_SYS_TIME) == 0 && prctl(PR_CAPBSET_READ, CAP_SYS_TIME) == 0);
    return self_exec("bounding");
}

static int child_bounding(void) {
    struct sets s;
    NEED(get(&s) == 0 && s.perm == (ALL & ~BIT(CAP_SYS_TIME)) && s.eff == s.perm);
    NEED(prctl(PR_CAPBSET_READ, CAP_SYS_TIME) == 0);
    return 0;
}

static int noroot(void) {
    NEED(prctl(PR_SET_SECUREBITS, SECBIT_NOROOT | SECBIT_NOROOT_LOCKED) == 0);
    NEED(prctl(PR_GET_SECUREBITS) == (SECBIT_NOROOT | SECBIT_NOROOT_LOCKED));
    NEED(prctl(PR_SET_SECUREBITS, 0) == -1 && errno == EPERM); /* locked */
    return self_exec("noroot");
}

static int child_noroot(void) {
    struct sets s;
    NEED(getuid() == 0 && get(&s) == 0 && s.perm == 0 && s.eff == 0);
    NEED(!can_read(secret));
    return 0;
}

/* a set-user-id root copy of this program in dir, run by uid 1000 */
static char suid[4096];

static int make_suid(void) {
    snprintf(suid, sizeof suid, "%s/captest-suid", dir);
    char buf[65536];
    FILE *in = fopen("/proc/self/exe", "rb"), *out = fopen(suid, "wb");
    size_t n;
    while (in && out && (n = fread(buf, 1, sizeof buf, in)) > 0)
        fwrite(buf, 1, n, out);
    int ok = in && out && fclose(out) == 0 && chmod(suid, 04755) == 0;
    if (in)
        fclose(in);
    return ok;
}

static int run_suid(int nnp) {
    pid_t pid = fork();
    if (pid == 0) {
        if (setuid(1000) == 0 && (!nnp || prctl(PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0) == 0))
            execl(suid, "captest", "--child", nnp ? "nnp" : "suid", dir, (char *)NULL);
        _exit(99);
    }
    int st;
    waitpid(pid, &st, 0);
    return WIFEXITED(st) ? WEXITSTATUS(st) : 98;
}

static int child_suid(void) {
    struct sets s;
    NEED(geteuid() == 0 && get(&s) == 0 && s.eff == ALL);
    return 0;
}

static int child_nnp(void) {
    struct sets s;
    NEED(geteuid() == 1000 && get(&s) == 0 && s.perm == 0);
    NEED(prctl(PR_GET_NO_NEW_PRIVS, 0, 0, 0, 0) == 1);
    NEED(prctl(PR_SET_NO_NEW_PRIVS, 0, 0, 0, 0) == -1 && errno == EINVAL); /* no way back */
    return 0;
}

static int status_lines(void) {
    NEED(set(BIT(CAP_KILL), BIT(CAP_KILL) | BIT(CAP_CHOWN), BIT(CAP_CHOWN)) == 0);
    NEED(prctl(PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0) == 0);
    FILE *f = fopen("/proc/self/status", "r");
    NEED(f);
    char line[256];
    int seen = 0;
    while (fgets(line, sizeof line, f)) {
        seen += strcmp(line, "CapInh:\t0000000000000001\n") == 0;
        seen += strcmp(line, "CapPrm:\t0000000000000021\n") == 0;
        seen += strcmp(line, "CapEff:\t0000000000000020\n") == 0;
        seen += strcmp(line, "CapBnd:\t000001ffffffffff\n") == 0;
        seen += strcmp(line, "CapAmb:\t0000000000000000\n") == 0;
        seen += strcmp(line, "NoNewPrivs:\t1\n") == 0;
    }
    fclose(f);
    NEED(seen == 6);
    return 0;
}

static void in_child(const char *name, int (*f)(void)) {
    pid_t pid = fork();
    if (pid == 0) {
        int line = f();
        if (line)
            printf("captest: %s failed at line %d (errno %d)\n", name, line, errno);
        _exit(line != 0);
    }
    int st;
    waitpid(pid, &st, 0);
    check(name, WIFEXITED(st) && WEXITSTATUS(st) == 0);
}

static int child(const char *what) {
    static const struct { const char *name; int (*f)(void); } cases[] = {
        {"ambient", child_ambient}, {"bounding", child_bounding}, {"noroot", child_noroot},
        {"suid", child_suid}, {"nnp", child_nnp}};
    for (size_t i = 0; i < sizeof cases / sizeof cases[0]; i++)
        if (strcmp(what, cases[i].name) == 0) {
            int line = cases[i].f();
            if (line)
                printf("captest: child %s failed at line %d (errno %d)\n", what, line, errno);
            return line != 0;
        }
    return 2;
}

int main(int argc, char **argv) {
    static char path[4096];
    setvbuf(stdout, NULL, _IONBF, 0);
    if (argc < 2 || (strcmp(argv[1], "--child") == 0 && argc < 4)) {
        fprintf(stderr, "usage: captest <dir>\n");
        return 2;
    }
    dir = argc > 3 ? argv[3] : argv[1];
    snprintf(path, sizeof path, "%s/captest-secret", dir);
    secret = path;
    if (strcmp(argv[1], "--child") == 0)
        return child(argv[2]);
    int fd = open(secret, O_WRONLY | O_CREAT | O_TRUNC, 0); /* mode 0: only a capability reads it */
    check("setup", fd >= 0 && write(fd, "x", 1) == 1 && close(fd) == 0 && chown(secret, 0, 0) == 0 && chmod(secret, 0) == 0);
    in_child("root-sets", root_sets);
    in_child("drop-one", drop_one);
    in_child("setuid-drops", setuid_drops);
    in_child("keepcaps", keepcaps);
    in_child("seteuid", fsuid);
    in_child("ambient-exec", ambient);
    in_child("bounding-exec", bounding);
    in_child("noroot-exec", noroot);
    int made = make_suid();
    check("suid-exec", made && run_suid(0) == 0);
    check("no-new-privs", made && run_suid(1) == 0);
    unlink(suid);
    in_child("status", status_lines);
    unlink(secret);
    printf("captest: %s\n", failures ? "FAIL" : "ok");
    return failures != 0;
}
