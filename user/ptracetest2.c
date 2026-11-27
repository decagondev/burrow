/* ptracetest2.c - ptrace's system-call stops, single step, events and
 * group stops (W35-S03): a small tracer that follows a child's system calls
 * with PTRACE_SYSCALL and TRACESYSGOOD, checks PTRACE_GET_SYSCALL_INFO,
 * turns one call into another and skips one at its entry stop; a
 * single-stepper that counts the instructions of a fixed block across a
 * SYSCALL (204, as on the host's Linux) and never sees its own TF; a tracer
 * that follows a fork, a thread and an execve with TRACEFORK, TRACECLONE,
 * TRACEEXEC and TRACEEXIT (GETEVENTMSG each time), and hears every exit;
 * EXITKILL; and a seized tracee's group stop, PTRACE_LISTEN and SIGCONT.
 * Every tracer is an ancestor of its tracee (it passes as a user on the
 * host's Linux under Yama's ptrace_scope 1, and as root on Burrow). Prints
 * "ptracetest2: ok" when every check holds; never leaves a child behind.
 * Docs: docs/04-plan/waves/WAVE-35-debugging.md (S03). */
#define _GNU_SOURCE
#include <linux/ptrace.h>
#include <poll.h>
#include <pthread.h>
#include <signal.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ptrace.h>
#include <sys/syscall.h>
#include <sys/user.h>
#include <sys/wait.h>
#include <time.h>
#include <unistd.h>

#define WALL 0x40000000 /* __WALL */
#define SYSGOOD (SIGTRAP | 0x80)
#define STEPS 204       /* step_begin to step_end: 1 + 2*100 + 1 + 1 + 1 */

static int failures;

static void check(int ok, const char *what) {
    printf("ptracetest2: %s %s\n", what, ok ? "ok" : "FAIL");
    failures += !ok;
}

static void nap(long ms) {
    struct timespec ts = {0, ms * 1000000};
    while (nanosleep(&ts, &ts) != 0) {
    }
}

static int stopped_by(int st, int sig) { return WIFSTOPPED(st) && WSTOPSIG(st) == sig; }
static int event_of(int st) { return st >> 16; }

static long sys1(long nr, long a) {
    long r;
    __asm__ volatile("syscall" : "=a"(r) : "a"(nr), "D"(a) : "rcx", "r11", "memory");
    return r;
}

static long sys3(long nr, long a, long b, long c) {
    long r;
    __asm__ volatile("syscall" : "=a"(r) : "a"(nr), "D"(a), "S"(b), "d"(c) : "rcx", "r11", "memory");
    return r;
}

/* int3, then the block a tracer single-steps: 204 instructions. */
__asm__(".text\n.globl step_code\nstep_code:\n\tint3\n.globl step_begin\nstep_begin:\n"
        "\tmov $100, %ecx\n1:\tdec %ecx\n\tjnz 1b\n\tmov $39, %eax\n\tsyscall\n\tnop\n"
        ".globl step_end\nstep_end:\n\tret\n");
extern void step_code(void);
extern char step_begin[], step_end[];

/* A child that is traced and stopped (0 in the child, once continued). */
static pid_t traced_child(void) {
    pid_t pid = fork();
    if (pid == 0) {
        ptrace(PTRACE_TRACEME, 0, 0, 0);
        raise(SIGSTOP);
        return 0;
    }
    int st;
    return waitpid(pid, &st, 0) == pid && stopped_by(st, SIGSTOP) ? pid : -1;
}

/* What the syscall-stop child does once continued; its exit says whether
 * the changed and skipped calls answered as the tracer made them. */
static void sys_child(void) {
    char c = 0;
    long a = sys1(SYS_getpid, 0), b = sys1(SYS_getpid, 0), d = sys1(SYS_getpid, 0);
    long pp = sys1(SYS_getppid, 0);
    long w = sys3(SYS_write, -1, (long)&c, 1);
    long changed = sys1(SYS_getpid, 0x5eed); /* the tracer makes it getppid */
    long skipped = sys1(SYS_getuid, 0x5eed); /* ...and skips this one: 4242 */
    int ok = a == b && b == d && w == -9 && changed == pp && skipped == 4242;
    sys1(SYS_exit_group, ok ? 0 : 1);
}

static const long want_calls[] = {SYS_rt_sigprocmask, SYS_getpid, SYS_getpid, SYS_getpid, SYS_getppid,
                                  SYS_write,          SYS_getppid, -1,         SYS_exit_group};
#define NWANT (int)(sizeof want_calls / sizeof want_calls[0])

static void t_syscalls(void) {
    pid_t pid = traced_child();
    if (pid == 0) sys_child();
    int st, ok = pid > 0 && ptrace(PTRACE_SETOPTIONS, pid, 0, PTRACE_O_TRACESYSGOOD) == 0;
    int n = 0, in = 0, info_ok = 1, err_seen = 0;
    while (ok && ptrace(PTRACE_SYSCALL, pid, 0, 0) == 0 && waitpid(pid, &st, 0) == pid && stopped_by(st, SYSGOOD)) {
        struct ptrace_syscall_info si;
        long size = ptrace(PTRACE_GET_SYSCALL_INFO, pid, sizeof si, &si);
        if (si.arch != 0xC000003E) info_ok = 0;
        if (si.op == PTRACE_SYSCALL_INFO_ENTRY) {
            info_ok &= !in && size == 80;
            in = 1;
            struct user_regs_struct r;
            ptrace(PTRACE_GETREGS, pid, 0, &r);
            info_ok &= r.orig_rax == si.entry.nr && r.rdi == si.entry.args[0] && (long)r.rax == -38;
            if (si.entry.args[0] == 0x5eed && si.entry.nr == SYS_getpid) r.orig_rax = SYS_getppid;
            if (si.entry.args[0] == 0x5eed && si.entry.nr == SYS_getuid) r.orig_rax = -1, r.rax = 4242;
            if (si.entry.args[0] == 0x5eed) ptrace(PTRACE_SETREGS, pid, 0, &r);
            if (n < NWANT) ok &= (long)r.orig_rax == want_calls[n];
            n++;
        } else if (si.op == PTRACE_SYSCALL_INFO_EXIT) {
            info_ok &= in && size == 33;
            in = 0;
            err_seen += si.exit.is_error && si.exit.rval == -9;
        } else {
            info_ok = 0;
        }
    }
    printf("ptracetest2: %d calls traced\n", n);
    check(ok && n == NWANT && WIFEXITED(st) && WEXITSTATUS(st) == 0, "syscall-stops");
    check(info_ok && err_seen == 1, "syscall-info");
}

static void t_single_step(void) {
    pid_t pid = traced_child();
    if (pid == 0) {
        step_code();
        _exit(3);
    }
    int st, ok = pid > 0 && ptrace(PTRACE_CONT, pid, 0, 0) == 0 && waitpid(pid, &st, 0) == pid && stopped_by(st, SIGTRAP);
    struct user_regs_struct r;
    ok = ok && ptrace(PTRACE_GETREGS, pid, 0, &r) == 0 && r.rip == (unsigned long)step_begin;
    int steps = 0, tf_seen = 0;
    while (ok && r.rip != (unsigned long)step_end && steps < 1000) {
        ok = ptrace(PTRACE_SINGLESTEP, pid, 0, 0) == 0 && waitpid(pid, &st, 0) == pid && stopped_by(st, SIGTRAP);
        ok = ok && ptrace(PTRACE_GETREGS, pid, 0, &r) == 0;
        tf_seen |= (r.eflags & 0x100) != 0;
        steps++;
    }
    printf("ptracetest2: %d steps\n", steps);
    ptrace(PTRACE_CONT, pid, 0, 0);
    check(ok && steps == STEPS && !tf_seen, "single-step");
    check(waitpid(pid, &st, 0) == pid && WIFEXITED(st) && WEXITSTATUS(st) == 3, "step-then-run");
}

static void *thread_main(void *arg) { return arg; }

/* fork a child that exits 5, run a thread, then exec "--exit 9". */
static void events_child(char *self) {
    pid_t g = fork();
    if (g == 0) _exit(5);
    int st;
    if (waitpid(g, &st, 0) != g || !WIFEXITED(st) || WEXITSTATUS(st) != 5) _exit(1);
    pthread_t th;
    if (pthread_create(&th, 0, thread_main, 0) != 0 || pthread_join(th, 0) != 0) _exit(2);
    execl(self, "ptracetest2", "--exit", "9", (char *)0);
    _exit(3);
}

static void t_events(char *self) {
    pid_t pid = traced_child();
    if (pid == 0) events_child(self);
    long opts = PTRACE_O_TRACEFORK | PTRACE_O_TRACECLONE | PTRACE_O_TRACEEXEC | PTRACE_O_TRACEEXIT;
    int ok = pid > 0 && ptrace(PTRACE_SETOPTIONS, pid, 0, opts) == 0 && ptrace(PTRACE_CONT, pid, 0, 0) == 0;
    int ev[8] = {0}, firsts = 0, exits = 0, msgs = 1, st;
    pid_t news[4] = {0}, w;
    while (ok && (w = waitpid(-1, &st, WALL)) > 0) {
        if (WIFEXITED(st) || WIFSIGNALED(st)) {
            exits++;
            if (w == pid) break;
            continue;
        }
        unsigned long msg = 0;
        int sig = 0, e = event_of(st);
        if (e > 0 && e < 8) {
            ev[e]++;
            ptrace(PTRACE_GETEVENTMSG, w, 0, &msg);
            if (e == PTRACE_EVENT_FORK || e == PTRACE_EVENT_CLONE) news[e == PTRACE_EVENT_CLONE] = (pid_t)msg;
            if (e == PTRACE_EVENT_EXEC) msgs &= msg == (unsigned long)pid;
            if (e == PTRACE_EVENT_EXIT && w == pid) msgs &= msg == 9 << 8;
        } else if (stopped_by(st, SIGSTOP) && w != pid) {
            firsts++; /* a followed child's first stop */
        } else if (WIFSTOPPED(st)) {
            sig = WSTOPSIG(st) == SIGTRAP ? 0 : WSTOPSIG(st); /* SIGCHLD: on to the child */
        }
        ptrace(PTRACE_CONT, w, 0, sig);
    }
    printf("ptracetest2: events fork %d clone %d exec %d exit %d, %d first stops, %d exits\n", ev[1], ev[3], ev[4],
           ev[6], firsts, exits);
    check(ok && ev[PTRACE_EVENT_FORK] == 1 && ev[PTRACE_EVENT_CLONE] == 1 && news[0] > 0 && news[1] > 0, "fork-clone-events");
    check(ev[PTRACE_EVENT_EXEC] == 1 && ev[PTRACE_EVENT_EXIT] == 3 && msgs, "exec-exit-events");
    check(firsts == 2 && exits == 3 && WIFEXITED(st) && WEXITSTATUS(st) == 9, "followed-children");
}

static void t_exitkill(void) {
    int alive[2], says[2];
    if (pipe(alive) != 0 || pipe(says) != 0) {
        check(0, "exitkill");
        return;
    }
    pid_t t = fork();
    if (t == 0) {
        pid_t c = traced_child();
        if (c == 0) {
            for (;;) pause(); /* holds alive[1] until it is killed */
        }
        write(says[1], &c, sizeof c);
        ptrace(PTRACE_SETOPTIONS, c, 0, PTRACE_O_EXITKILL);
        _exit(0); /* without letting c go */
    }
    close(alive[1]);
    close(says[1]);
    pid_t c = 0;
    read(says[0], &c, sizeof c);
    int st;
    waitpid(t, &st, 0);
    struct pollfd p = {alive[0], POLLIN, 0};
    char b;
    int gone = poll(&p, 1, 5000) == 1 && read(alive[0], &b, 1) == 0;
    if (!gone && c > 0) kill(c, SIGKILL);
    close(alive[0]);
    close(says[0]);
    check(gone, "exitkill");
}

static void t_listen(void) {
    pid_t pid = fork();
    if (pid == 0) {
        for (;;) nap(5);
    }
    int st, ok = ptrace(PTRACE_SEIZE, pid, 0, 0) == 0 && kill(pid, SIGSTOP) == 0;
    ok = ok && waitpid(pid, &st, 0) == pid && stopped_by(st, SIGSTOP) && event_of(st) == 0;
    ok = ok && ptrace(PTRACE_CONT, pid, 0, SIGSTOP) == 0; /* into the group stop */
    ok = ok && waitpid(pid, &st, 0) == pid && stopped_by(st, SIGSTOP) && event_of(st) == PTRACE_EVENT_STOP;
    int group = ok;
    ok = ok && ptrace(PTRACE_LISTEN, pid, 0, 0) == 0;
    nap(50);
    ok = ok && waitpid(pid, &st, WNOHANG) == 0; /* listening: still stopped */
    ok = ok && kill(pid, SIGCONT) == 0;
    ok = ok && waitpid(pid, &st, 0) == pid && WIFSTOPPED(st) && event_of(st) == PTRACE_EVENT_STOP;
    ok = ok && ptrace(PTRACE_CONT, pid, 0, 0) == 0;
    ok = ok && waitpid(pid, &st, 0) == pid && stopped_by(st, SIGCONT) && ptrace(PTRACE_CONT, pid, 0, 0) == 0;
    kill(pid, SIGKILL);
    int end = waitpid(pid, &st, 0) == pid && WIFSIGNALED(st) && WTERMSIG(st) == SIGKILL;
    check(group, "group-stop");
    check(ok && end, "listen");
}

int main(int argc, char **argv) {
    if (argc == 3 && strcmp(argv[1], "--exit") == 0) return atoi(argv[2]);
    setvbuf(stdout, 0, _IONBF, 0);
    t_syscalls();
    t_single_step();
    t_events("/proc/self/exe");
    t_exitkill();
    t_listen();
    if (failures == 0) printf("ptracetest2: ok\n");
    return failures != 0;
}
