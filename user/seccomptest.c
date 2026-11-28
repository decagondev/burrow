/* seccomptest.c - seccomp (W38-S02): strict mode, each filter action
 * (KILL_PROCESS, KILL_THREAD, TRAP with its siginfo and the number back in
 * RAX, ERRNO, TRACE without a tracer and with one that skips the call,
 * LOG, ALLOW), a filter on an argument, two filters' strictest answer,
 * inheritance by fork and execve, no_new_privs required of a user, TSYNC
 * over threads, the programs the checker refuses, GET_ACTION_AVAIL and
 * GET_NOTIF_SIZES, prctl's PR_GET_SECCOMP and /proc/self/status's lines.
 * Each case runs in a child. Usage: seccomptest (as root; on the host's
 * Linux and on Burrow). Prints "seccomptest: <case> ok|FAIL", then
 * "seccomptest: ok" or "seccomptest: FAIL".
 * Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S02). */
#define _GNU_SOURCE
#include <errno.h>
#include <linux/audit.h>
#include <linux/filter.h>
#include <linux/seccomp.h>
#include <pthread.h>
#include <signal.h>
#include <stddef.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/prctl.h>
#include <sys/ptrace.h>
#include <sys/syscall.h>
#include <sys/user.h>
#include <sys/wait.h>
#include <ucontext.h>
#include <unistd.h>

static int failures;

static void check(const char *name, int ok) {
    printf("seccomptest: %s %s\n", name, ok ? "ok" : "FAIL");
    failures += !ok;
}

#define NEED(x) do { if (!(x)) return __LINE__; } while (0)
#define LEN(a) (sizeof(a) / sizeof((a)[0]))
#define NR offsetof(struct seccomp_data, nr)
#define ARCH offsetof(struct seccomp_data, arch)
#define ARG0 offsetof(struct seccomp_data, args[0])

/* one call answered with ret; the rest allowed */
#define ON_CALL(call, ret)                                       \
    BPF_STMT(BPF_LD | BPF_W | BPF_ABS, ARCH),                    \
    BPF_JUMP(BPF_JMP | BPF_JEQ | BPF_K, AUDIT_ARCH_X86_64, 1, 0), \
    BPF_STMT(BPF_RET | BPF_K, SECCOMP_RET_KILL_PROCESS),         \
    BPF_STMT(BPF_LD | BPF_W | BPF_ABS, NR),                      \
    BPF_JUMP(BPF_JMP | BPF_JEQ | BPF_K, (call), 0, 1),           \
    BPF_STMT(BPF_RET | BPF_K, (ret)),                            \
    BPF_STMT(BPF_RET | BPF_K, SECCOMP_RET_ALLOW)

static long install(struct sock_filter *f, unsigned short n, unsigned flags) {
    struct sock_fprog p = {n, f};
    return syscall(SYS_seccomp, SECCOMP_SET_MODE_FILTER, flags, &p);
}

static int on_call(int call, unsigned ret, unsigned flags) {
    struct sock_filter f[] = {ON_CALL(call, ret)};
    return install(f, LEN(f), flags);
}

static int nnp(void) { return prctl(PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); }

/* runs f in a child; the child's wait status */
static int status_of(int (*f)(void)) {
    pid_t pid = fork();
    if (pid == 0) {
        int line = f();
        if (line)
            printf("seccomptest: failed at line %d (errno %d)\n", line, errno);
        _exit(line != 0);
    }
    int st;
    waitpid(pid, &st, 0);
    return st;
}

static void in_child(const char *name, int (*f)(void)) {
    int st = status_of(f);
    check(name, WIFEXITED(st) && WEXITSTATUS(st) == 0);
}

static int strict(void) {
    NEED(prctl(PR_GET_SECCOMP) == 0);
    if (syscall(SYS_seccomp, SECCOMP_SET_MODE_STRICT, 0, NULL))
        return __LINE__;
    syscall(SYS_write, 1, "", 0); /* allowed */
    syscall(SYS_getpid);          /* SIGKILL */
    return __LINE__;
}

static int errno_action(void) {
    NEED(nnp() == 0 && on_call(SYS_getppid, SECCOMP_RET_ERRNO | 77, 0) == 0);
    NEED(syscall(SYS_getppid) == -1 && errno == 77 && getpid() > 0);
    NEED(prctl(PR_GET_SECCOMP) == 2);
    return 0;
}

static int kill_process(void) {
    nnp();
    on_call(SYS_getppid, SECCOMP_RET_KILL_PROCESS, 0);
    syscall(SYS_getppid);
    return __LINE__;
}

static void *getppid_thread(void *x) {
    syscall(SYS_getppid); /* this thread dies alone */
    return x;
}

static int kill_thread(void) {
    pthread_t t;
    NEED(nnp() == 0 && on_call(SYS_getppid, SECCOMP_RET_KILL_THREAD, 0) == 0);
    NEED(pthread_create(&t, NULL, getppid_thread, NULL) == 0);
    usleep(200000);
    return 0; /* the process lives on */
}

static volatile int trapped_nr, trapped_arch, trapped_errno;
static volatile long trapped_rax;
static volatile void *trapped_addr;

static void on_sigsys(int sig, siginfo_t *si, void *uc) {
    ucontext_t *u = uc;
    trapped_nr = si->si_syscall;
    trapped_arch = si->si_arch;
    trapped_errno = si->si_errno;
    trapped_addr = si->si_call_addr;
    trapped_rax = u->uc_mcontext.gregs[REG_RAX];
    u->uc_mcontext.gregs[REG_RAX] = 4242; /* the call's answer */
    (void)sig;
}

static int trap(void) {
    struct sigaction sa = {.sa_sigaction = on_sigsys, .sa_flags = SA_SIGINFO};
    NEED(sigaction(SIGSYS, &sa, NULL) == 0);
    NEED(nnp() == 0 && on_call(SYS_getppid, SECCOMP_RET_TRAP | 9, 0) == 0);
    long r = syscall(SYS_getppid);
    NEED(r == 4242 && trapped_nr == SYS_getppid && trapped_arch == (int)AUDIT_ARCH_X86_64);
    NEED(trapped_errno == 9 && trapped_rax == SYS_getppid && trapped_addr != NULL);
    return 0;
}

static int trace_alone(void) {
    NEED(nnp() == 0 && on_call(SYS_getppid, SECCOMP_RET_TRACE | 3, 0) == 0);
    NEED(syscall(SYS_getppid) == -1 && errno == ENOSYS); /* no tracer */
    return 0;
}

static int traced_child(void) {
    if (ptrace(PTRACE_TRACEME, 0, 0, 0) || raise(SIGSTOP))
        return __LINE__;
    NEED(nnp() == 0 && on_call(SYS_getppid, SECCOMP_RET_TRACE | 3, 0) == 0);
    NEED(syscall(SYS_getppid) == 1234); /* the tracer skipped it and answered */
    return 0;
}

static int trace_tracer(void) {
    pid_t pid = fork();
    if (pid == 0)
        _exit(traced_child() != 0);
    int st;
    unsigned long msg = 0;
    struct user_regs_struct r;
    NEED(waitpid(pid, &st, 0) == pid && WIFSTOPPED(st));
    NEED(ptrace(PTRACE_SETOPTIONS, pid, 0, PTRACE_O_TRACESECCOMP) == 0);
    NEED(ptrace(PTRACE_CONT, pid, 0, 0) == 0);
    NEED(waitpid(pid, &st, 0) == pid && WIFSTOPPED(st) && st >> 8 == (SIGTRAP | PTRACE_EVENT_SECCOMP << 8));
    NEED(ptrace(PTRACE_GETEVENTMSG, pid, 0, &msg) == 0 && msg == 3);
    NEED(ptrace(PTRACE_GETREGS, pid, 0, &r) == 0 && r.orig_rax == SYS_getppid);
    r.orig_rax = -1; /* skip it */
    r.rax = 1234;
    NEED(ptrace(PTRACE_SETREGS, pid, 0, &r) == 0 && ptrace(PTRACE_CONT, pid, 0, 0) == 0);
    NEED(waitpid(pid, &st, 0) == pid && WIFEXITED(st) && WEXITSTATUS(st) == 0);
    return 0;
}

static int log_allow(void) {
    NEED(nnp() == 0 && on_call(SYS_getppid, SECCOMP_RET_LOG, SECCOMP_FILTER_FLAG_LOG) == 0);
    NEED(syscall(SYS_getppid) == getppid());
    NEED(on_call(SYS_getuid, SECCOMP_RET_ALLOW, 0) == 0 && getuid() == 0);
    return 0;
}

static int argument(void) {
    struct sock_filter f[] = {
        BPF_STMT(BPF_LD | BPF_W | BPF_ABS, NR),
        BPF_JUMP(BPF_JMP | BPF_JEQ | BPF_K, SYS_dup, 0, 3),
        BPF_STMT(BPF_LD | BPF_W | BPF_ABS, ARG0),
        BPF_JUMP(BPF_JMP | BPF_JEQ | BPF_K, 2, 0, 1),
        BPF_STMT(BPF_RET | BPF_K, SECCOMP_RET_ERRNO | EBADF),
        BPF_STMT(BPF_RET | BPF_K, SECCOMP_RET_ALLOW),
    };
    NEED(nnp() == 0 && install(f, LEN(f), 0) == 0);
    int fd = dup(1);
    NEED(fd > 2 && close(fd) == 0);
    NEED(dup(2) == -1 && errno == EBADF);
    return 0;
}

static int stacking(void) {
    NEED(nnp() == 0);
    NEED(on_call(SYS_getppid, SECCOMP_RET_ERRNO | 5, 0) == 0);
    NEED(on_call(SYS_getppid, SECCOMP_RET_ERRNO | 6, 0) == 0); /* a tie: the newest's data */
    NEED(syscall(SYS_getppid) == -1 && errno == 6);
    NEED(on_call(SYS_getppid, SECCOMP_RET_ALLOW, 0) == 0); /* a looser filter changes nothing */
    NEED(syscall(SYS_getppid) == -1 && errno == 6);
    return 0;
}

static int forked(void) {
    NEED(nnp() == 0 && on_call(SYS_getppid, SECCOMP_RET_ERRNO | 8, 0) == 0);
    pid_t pid = fork();
    if (pid == 0)
        _exit(!(syscall(SYS_getppid) == -1 && errno == 8));
    int st;
    NEED(waitpid(pid, &st, 0) == pid && WIFEXITED(st) && WEXITSTATUS(st) == 0);
    execl("/proc/self/exe", "seccomptest", "--child-exec", (char *)NULL);
    return __LINE__;
}

static int child_exec(void) {
    NEED(syscall(SYS_getppid) == -1 && errno == 8 && prctl(PR_GET_SECCOMP) == 2);
    return 0;
}

static int needs_nnp(void) {
    NEED(setuid(1000) == 0);
    NEED(on_call(SYS_getppid, SECCOMP_RET_ERRNO | 1, 0) == -1 && errno == EACCES);
    NEED(nnp() == 0 && on_call(SYS_getppid, SECCOMP_RET_ERRNO | 1, 0) == 0);
    return 0;
}

static volatile int tsync_ok;

static void *tsync_thread(void *x) {
    usleep(100000); /* the main thread installs meanwhile */
    tsync_ok = syscall(SYS_getppid) == -1 && errno == 11;
    return x;
}

static int tsync(void) {
    pthread_t t;
    NEED(pthread_create(&t, NULL, tsync_thread, NULL) == 0);
    NEED(nnp() == 0 && on_call(SYS_getppid, SECCOMP_RET_ERRNO | 11, SECCOMP_FILTER_FLAG_TSYNC) == 0);
    NEED(pthread_join(t, NULL) == 0 && tsync_ok);
    return 0;
}

static int refused(void) {
    struct sock_filter backwards[] = {BPF_STMT(BPF_RET | BPF_K, SECCOMP_RET_ALLOW), BPF_JUMP(BPF_JMP | BPF_JA, -2, 0, 0)};
    struct sock_filter unaligned[] = {BPF_STMT(BPF_LD | BPF_W | BPF_ABS, 2), BPF_STMT(BPF_RET | BPF_K, SECCOMP_RET_ALLOW)};
    struct sock_filter outside[] = {BPF_STMT(BPF_LD | BPF_W | BPF_ABS, 64), BPF_STMT(BPF_RET | BPF_K, SECCOMP_RET_ALLOW)};
    struct sock_filter noret[] = {BPF_STMT(BPF_LD | BPF_W | BPF_ABS, 0)};
    static struct sock_filter big[BPF_MAXINSNS + 1];
    for (size_t i = 0; i < LEN(big); i++)
        big[i] = (struct sock_filter)BPF_STMT(BPF_RET | BPF_K, SECCOMP_RET_ALLOW);
    NEED(nnp() == 0);
    NEED(install(backwards, LEN(backwards), 0) == -1 && errno == EINVAL);
    NEED(install(unaligned, LEN(unaligned), 0) == -1 && errno == EINVAL);
    NEED(install(outside, LEN(outside), 0) == -1 && errno == EINVAL);
    NEED(install(noret, LEN(noret), 0) == -1 && errno == EINVAL);
    NEED(install(big, LEN(big), 0) == -1 && errno == EINVAL);
    NEED(install(big, 0, 0) == -1 && errno == EINVAL);
    NEED(on_call(SYS_getppid, SECCOMP_RET_ALLOW, 1 << 30) == -1 && errno == EINVAL); /* an unknown flag */
    NEED(prctl(PR_GET_SECCOMP) == 0);
    return 0;
}

static int avail(void) {
    unsigned ok[] = {SECCOMP_RET_KILL_PROCESS, SECCOMP_RET_KILL_THREAD, SECCOMP_RET_TRAP, SECCOMP_RET_ERRNO,
                     SECCOMP_RET_TRACE, SECCOMP_RET_LOG, SECCOMP_RET_ALLOW};
    for (size_t i = 0; i < LEN(ok); i++)
        NEED(syscall(SYS_seccomp, SECCOMP_GET_ACTION_AVAIL, 0, &ok[i]) == 0);
    unsigned bad = 0x12340000;
    NEED(syscall(SYS_seccomp, SECCOMP_GET_ACTION_AVAIL, 0, &bad) == -1 && errno == EOPNOTSUPP);
    struct seccomp_notif_sizes sz;
    NEED(syscall(SYS_seccomp, SECCOMP_GET_NOTIF_SIZES, 0, &sz) == 0 && sz.seccomp_data == sizeof(struct seccomp_data));
    return 0;
}

static int status_lines(void) {
    NEED(nnp() == 0 && on_call(SYS_getppid, SECCOMP_RET_ALLOW, 0) == 0 && on_call(SYS_getuid, SECCOMP_RET_ALLOW, 0) == 0);
    FILE *f = fopen("/proc/self/status", "r");
    NEED(f);
    char line[256];
    int seen = 0;
    while (fgets(line, sizeof line, f)) {
        seen += strcmp(line, "Seccomp:\t2\n") == 0;
        seen += strcmp(line, "Seccomp_filters:\t2\n") == 0;
    }
    fclose(f);
    NEED(seen == 2);
    return 0;
}

int main(int argc, char **argv) {
    if (argc > 1 && strcmp(argv[1], "--child-exec") == 0)
        return child_exec() != 0;
    setvbuf(stdout, NULL, _IONBF, 0);
    int st = status_of(strict);
    check("strict", WIFSIGNALED(st) && WTERMSIG(st) == SIGKILL);
    in_child("errno", errno_action);
    st = status_of(kill_process);
    check("kill-process", WIFSIGNALED(st) && WTERMSIG(st) == SIGSYS);
    in_child("kill-thread", kill_thread);
    in_child("trap", trap);
    in_child("trace-alone", trace_alone);
    in_child("trace-skip", trace_tracer);
    in_child("log", log_allow);
    in_child("argument", argument);
    in_child("stacking", stacking);
    in_child("fork-exec", forked);
    in_child("needs-nnp", needs_nnp);
    in_child("tsync", tsync);
    in_child("refused", refused);
    in_child("action-avail", avail);
    in_child("status", status_lines);
    printf("seccomptest: %s\n", failures ? "FAIL" : "ok");
    return failures != 0;
}
