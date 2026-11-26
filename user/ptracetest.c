/* ptracetest.c - ptrace (W35-S02): PTRACE_TRACEME and execve's SIGTRAP
 * stop; PEEKDATA/POKEDATA; GETREGS, SETREGS, PEEKUSER; GETFPREGS and
 * NT_X86_XSTATE (ymm registers read and written); signal-delivery stops, a
 * signal suppressed and one delivered; ATTACH to a computing child and
 * DETACH; SEIZE and INTERRUPT of a blocked read that runs again; an int3
 * breakpoint written into a page of text that the tracer and a fresh exec
 * of the same program also run, and which neither sees; /proc/<pid>/mem
 * and process_vm_readv; PR_SET_DUMPABLE and who may attach; a parent that
 * never sees its child's ptrace stops, and a tracer that is not the parent
 * seeing the exit. Every tracer is an ancestor of its tracee, so it passes
 * on the host's Linux under Yama's ptrace_scope 1 as a user, and on Burrow
 * as root. Prints "ptracetest: ok" when every check holds. Never leaves a
 * child behind. Docs: docs/04-plan/waves/WAVE-35-debugging.md. */
#define _GNU_SOURCE
#include <elf.h>
#include <fcntl.h>
#include <signal.h>
#include <stddef.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/prctl.h>
#include <sys/ptrace.h>
#include <sys/syscall.h>
#include <sys/uio.h>
#include <sys/user.h>
#include <sys/wait.h>
#include <time.h>
#include <unistd.h>

#define ERESTARTSYS 512
#define WALL 0x40000000 /* __WALL */

static int failures;
static volatile long secret = 0x1234, secret2 = 0x1111, spin_flag, spins;
static volatile int usr1;
static const uint8_t pat0[32] = {0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d,
                                 0x1e, 0x1f, 0x20, 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x29, 0x2a, 0x2b,
                                 0x2c, 0x2d, 0x2e, 0x2f};
static uint8_t pat1[32];

static void check(int ok, const char *what) {
    printf("ptracetest: %s %s\n", what, ok ? "ok" : "FAIL");
    fflush(stdout);
    failures += !ok;
}

static void nap(long ms) {
    struct timespec ts = {0, ms * 1000000};
    while (nanosleep(&ts, &ts) != 0) {
    }
}

__attribute__((noinline)) static int bp_target(void) {
    __asm__ volatile("");
    return 42;
}

static void on_usr1(int s) { (void)s; usr1++; }

static int stopped_by(int st, int sig) { return WIFSTOPPED(st) && WSTOPSIG(st) == sig; }
static int exited_with(int st, int code) { return WIFEXITED(st) && WEXITSTATUS(st) == code; }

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

/* kill(getpid(), SIGSTOP) with rbx = 0x1111 around it; rbx afterwards. */
static long stop_with_rbx(void) {
    long out, me = getpid();
    __asm__ volatile("mov $0x1111, %%rbx\n\tmov $62, %%eax\n\tmov %1, %%rdi\n\tmov $19, %%esi\n\tsyscall\n\tmov %%rbx, %0"
                     : "=r"(out) : "r"(me) : "rax", "rbx", "rcx", "rdx", "rsi", "rdi", "r11", "memory");
    return out;
}

static void t_traceme_exec(void) {
    pid_t pid = fork();
    if (pid == 0) {
        ptrace(PTRACE_TRACEME, 0, 0, 0);
        execl("/proc/self/exe", "ptracetest", "--exit", "7", (char *)0);
        _exit(99);
    }
    int st, ok = waitpid(pid, &st, 0) == pid && stopped_by(st, SIGTRAP);
    struct user_regs_struct r;
    ok = ok && ptrace(PTRACE_GETREGS, pid, 0, &r) == 0 && r.orig_rax == SYS_execve && r.rax == 0;
    ptrace(PTRACE_CONT, pid, 0, 0);
    check(ok && waitpid(pid, &st, 0) == pid && exited_with(st, 7), "traceme-exec");
}

static void t_peek_poke_regs(void) {
    pid_t pid = traced_child();
    if (pid == 0) _exit(secret == 0x5678 && stop_with_rbx() == 0x2222 ? 0 : 1);
    int st, ok = pid > 0 && ptrace(PTRACE_PEEKDATA, pid, &secret, 0) == 0x1234;
    ok = ok && ptrace(PTRACE_POKEDATA, pid, &secret, 0x5678) == 0;
    check(ok, "peek-poke");
    ptrace(PTRACE_CONT, pid, 0, 0);
    struct user_regs_struct r;
    ok = waitpid(pid, &st, 0) == pid && stopped_by(st, SIGSTOP) && ptrace(PTRACE_GETREGS, pid, 0, &r) == 0;
    ok = ok && r.rbx == 0x1111 && r.orig_rax == SYS_kill && r.rax == 0;
    r.rbx = 0x2222;
    ok = ok && ptrace(PTRACE_SETREGS, pid, 0, &r) == 0;
    ok = ok && ptrace(PTRACE_PEEKUSER, pid, offsetof(struct user, regs.rbx), 0) == 0x2222;
    ptrace(PTRACE_CONT, pid, 0, 0);
    check(ok && waitpid(pid, &st, 0) == pid && exited_with(st, 0), "regs");
}

static int has_avx(void) {
    unsigned a, b, c, d, lo, hi;
    __asm__ volatile("cpuid" : "=a"(a), "=b"(b), "=c"(c), "=d"(d) : "a"(1), "c"(0));
    if ((c & (1u << 27 | 1u << 28)) != (1u << 27 | 1u << 28)) return 0;
    __asm__ volatile("xgetbv" : "=a"(lo), "=d"(hi) : "c"(0));
    return (lo & 6) == 6;
}

static void t_avx(void) {
    if (!has_avx()) {
        printf("ptracetest: avx-regset skipped (no AVX)\n");
        return;
    }
    for (int i = 0; i < 32; i++) pat1[i] = (uint8_t)(0xa0 + i);
    pid_t pid = fork();
    if (pid == 0) {
        uint8_t got[32];
        long me = getpid();
        ptrace(PTRACE_TRACEME, 0, 0, 0);
        __asm__ volatile("vmovdqu (%1), %%ymm0\n\tmov $62, %%eax\n\tmov %2, %%rdi\n\tmov $19, %%esi\n\tsyscall\n\t"
                         "vmovdqu %%ymm1, (%0)\n\tvzeroupper"
                         :: "r"(got), "r"(pat0), "r"(me) : "rax", "rcx", "rsi", "rdi", "r11", "xmm0", "xmm1", "memory");
        _exit(memcmp(got, pat1, 32) ? 1 : 0);
    }
    static uint8_t area[8192];
    struct iovec iov = {area, sizeof area};
    struct user_fpregs_struct fp;
    int st, ok = waitpid(pid, &st, 0) == pid && stopped_by(st, SIGSTOP);
    ok = ok && ptrace(PTRACE_GETFPREGS, pid, 0, &fp) == 0 && memcmp(fp.xmm_space, pat0, 16) == 0;
    ok = ok && ptrace(PTRACE_GETREGSET, pid, NT_X86_XSTATE, &iov) == 0 && iov.iov_len >= 832;
    ok = ok && (*(uint64_t *)(area + 464) & 4) && memcmp(area + 576, pat0 + 16, 16) == 0;
    memcpy(area + 160 + 16, pat1, 16);
    memcpy(area + 576 + 16, pat1 + 16, 16);
    *(uint64_t *)(area + 512) |= 4;
    ok = ok && ptrace(PTRACE_SETREGSET, pid, NT_X86_XSTATE, &iov) == 0;
    ptrace(PTRACE_CONT, pid, 0, 0);
    check(ok && waitpid(pid, &st, 0) == pid && exited_with(st, 0), "avx-regset");
}

static void t_signals(void) {
    signal(SIGUSR1, on_usr1);
    pid_t pid = traced_child();
    if (pid == 0) {
        raise(SIGUSR1);
        raise(SIGUSR1);
        _exit(usr1);
    }
    siginfo_t si;
    int st, ok = pid > 0 && ptrace(PTRACE_CONT, pid, 0, 0) == 0;
    ok = ok && waitpid(pid, &st, 0) == pid && stopped_by(st, SIGUSR1);
    ok = ok && ptrace(PTRACE_GETSIGINFO, pid, 0, &si) == 0 && si.si_signo == SIGUSR1;
    ptrace(PTRACE_CONT, pid, 0, 0); /* suppressed */
    ok = ok && waitpid(pid, &st, 0) == pid && stopped_by(st, SIGUSR1);
    ptrace(PTRACE_CONT, pid, 0, SIGUSR1); /* delivered */
    check(ok && waitpid(pid, &st, 0) == pid && exited_with(st, 1), "signal-stops");
    signal(SIGUSR1, SIG_DFL);
}

static void t_attach(void) {
    pid_t pid = fork();
    if (pid == 0) {
        while (!spin_flag) spins++;
        _exit(3);
    }
    nap(20);
    int st, ok = ptrace(PTRACE_ATTACH, pid, 0, 0) == 0 && waitpid(pid, &st, 0) == pid && stopped_by(st, SIGSTOP);
    ok = ok && ptrace(PTRACE_POKEDATA, pid, &spin_flag, 1) == 0 && ptrace(PTRACE_DETACH, pid, 0, 0) == 0;
    check(ok && waitpid(pid, &st, 0) == pid && exited_with(st, 3), "attach-detach");
}

static void t_seize_interrupt(void) {
    int p[2];
    pipe(p);
    pid_t pid = fork();
    if (pid == 0) {
        char c = 0;
        close(p[1]);
        _exit(read(p[0], &c, 1) == 1 ? c : 100);
    }
    close(p[0]);
    nap(50);
    struct user_regs_struct r;
    int st, ok = ptrace(PTRACE_SEIZE, pid, 0, 0) == 0 && ptrace(PTRACE_INTERRUPT, pid, 0, 0) == 0;
    ok = ok && waitpid(pid, &st, 0) == pid && stopped_by(st, SIGTRAP) && st >> 16 == PTRACE_EVENT_STOP;
    ok = ok && ptrace(PTRACE_GETREGS, pid, 0, &r) == 0 && r.orig_rax == SYS_read && (long)r.rax == -ERESTARTSYS;
    ptrace(PTRACE_CONT, pid, 0, 0);
    nap(20);
    write(p[1], "Z", 1);
    close(p[1]);
    check(ok && waitpid(pid, &st, 0) == pid && exited_with(st, 'Z'), "seize-interrupt");
}

static void t_breakpoint(void) {
    uintptr_t at = (uintptr_t)bp_target;
    uint8_t orig = *(volatile uint8_t *)at;
    pid_t pid = traced_child();
    if (pid == 0) _exit(bp_target());
    long word = ptrace(PTRACE_PEEKTEXT, pid, at, 0);
    int st, ok = pid > 0 && ptrace(PTRACE_POKETEXT, pid, at, (word & ~0xFFL) | 0xCC) == 0;
    ok = ok && (ptrace(PTRACE_PEEKTEXT, pid, at, 0) & 0xFF) == 0xCC;
    int unshared = *(volatile uint8_t *)at == orig;
    pid_t fresh = fork();
    if (fresh == 0) {
        execl("/proc/self/exe", "ptracetest", "--byte", (char *)0);
        _exit(99);
    }
    unshared = unshared && waitpid(fresh, &st, 0) == fresh && exited_with(st, 0);
    struct user_regs_struct r;
    ptrace(PTRACE_CONT, pid, 0, 0);
    ok = ok && waitpid(pid, &st, 0) == pid && stopped_by(st, SIGTRAP);
    ok = ok && ptrace(PTRACE_GETREGS, pid, 0, &r) == 0 && r.rip == at + 1;
    r.rip = at;
    ok = ok && ptrace(PTRACE_POKETEXT, pid, at, word) == 0 && ptrace(PTRACE_SETREGS, pid, 0, &r) == 0;
    ptrace(PTRACE_CONT, pid, 0, 0);
    check(ok && waitpid(pid, &st, 0) == pid && exited_with(st, 42), "breakpoint");
    check(unshared, "breakpoint-unshared");
}

static void t_proc_mem(void) {
    pid_t pid = traced_child();
    if (pid == 0) _exit(secret2 == 0x2222 ? 0 : 1);
    char path[64];
    snprintf(path, sizeof path, "/proc/%d/mem", (int)pid);
    long v = 0, w = 0x2222, v2 = 0;
    int fd = open(path, O_RDWR), st;
    int ok = fd >= 0 && pread(fd, &v, 8, (off_t)(uintptr_t)&secret2) == 8 && v == 0x1111;
    ok = ok && pwrite(fd, &w, 8, (off_t)(uintptr_t)&secret2) == 8 && pread(fd, &v, 8, 16) < 0;
    close(fd);
    struct iovec l = {&v2, 8}, rv = {(void *)&secret2, 8};
    int vm = process_vm_readv(pid, &l, 1, &rv, 1, 0) == 8 && v2 == 0x2222;
    ptrace(PTRACE_CONT, pid, 0, 0);
    check(ok && waitpid(pid, &st, 0) == pid && exited_with(st, 0), "proc-mem");
    check(vm, "process-vm");
}

static void t_permissions(void) {
    int ok = prctl(PR_GET_DUMPABLE) == 1 && prctl(PR_SET_DUMPABLE, 0) == 0 && prctl(PR_GET_DUMPABLE) == 0;
    check(ok && prctl(PR_SET_DUMPABLE, 1) == 0 && prctl(PR_SET_DUMPABLE, 2) < 0, "dumpable");
    pid_t x = fork();
    if (x == 0) { /* a user (on Burrow: root drops to 1000) attaching its own child */
        if (getuid() == 0 && (setresgid(1000, 1000, 1000) || setresuid(1000, 1000, 1000))) _exit(2);
        int ready[2], go[2];
        pipe(ready);
        pipe(go);
        pid_t y = fork();
        if (y == 0) {
            char c;
            prctl(PR_SET_DUMPABLE, 0);
            write(ready[1], "r", 1);
            read(go[0], &c, 1);
            prctl(PR_SET_DUMPABLE, 1);
            write(ready[1], "r", 1);
            for (;;) pause();
        }
        char c;
        read(ready[0], &c, 1);
        int refused = ptrace(PTRACE_ATTACH, y, 0, 0) < 0;
        write(go[1], "g", 1);
        read(ready[0], &c, 1);
        int seized = ptrace(PTRACE_SEIZE, y, 0, 0) == 0;
        int parent = ptrace(PTRACE_SEIZE, getppid(), 0, 0) < 0;
        kill(y, SIGKILL);
        waitpid(y, 0, 0);
        _exit(refused && seized && parent ? 0 : 1);
    }
    int st;
    check(waitpid(x, &st, 0) == x && exited_with(st, 0), "permissions");
}

/* The tracer is a's grandparent; its parent m never sees a's stop. */
static void t_parent_not_told(void) {
    int up[2], down[2];
    pipe(up);
    pipe(down);
    pid_t m = fork();
    if (m == 0) {
        pid_t a = fork(), w;
        if (a == 0)
            for (;;) pause();
        int st;
        char c;
        write(up[1], &a, sizeof a);
        read(down[0], &c, 1);
        w = waitpid(a, &st, WUNTRACED | WNOHANG);
        write(up[1], &w, sizeof w);
        w = waitpid(a, &st, 0);
        _exit(w == a && WIFSIGNALED(st) && WTERMSIG(st) == SIGKILL ? 0 : 1);
    }
    pid_t a, w = -1;
    int st;
    read(up[0], &a, sizeof a);
    int ok = ptrace(PTRACE_ATTACH, a, 0, 0) == 0 && waitpid(a, &st, WALL) == a && stopped_by(st, SIGSTOP);
    write(down[1], "s", 1);
    read(up[0], &w, sizeof w);
    check(ok && w == 0, "parent-not-told");
    ok = ptrace(PTRACE_KILL, a, 0, 0) == 0 && waitpid(a, &st, WALL) == a && WIFSIGNALED(st);
    check(ok && waitpid(m, &st, 0) == m && exited_with(st, 0), "tracer-sees-exit");
}

int main(int argc, char **argv) {
    if (argc == 3 && strcmp(argv[1], "--exit") == 0) return atoi(argv[2]);
    if (argc == 2 && strcmp(argv[1], "--byte") == 0) return *(volatile uint8_t *)bp_target == 0xCC;
    setvbuf(stdout, 0, _IONBF, 0);
    t_traceme_exec();
    t_peek_poke_regs();
    t_avx();
    t_signals();
    t_attach();
    t_seize_interrupt();
    t_breakpoint();
    t_proc_mem();
    t_permissions();
    t_parent_not_told();
    if (failures == 0) printf("ptracetest: ok\n");
    return failures != 0;
}
