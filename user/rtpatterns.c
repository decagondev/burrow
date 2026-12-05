/* rtpatterns.c - the fault tricks managed runtimes and Rust play, checked
 * against Linux's answers (W44). S01's cases: a fault reported with Linux's
 * si_code, si_addr and sigcontext (err, trapno, cr2) for a load and a store
 * through null, a write to a read-only page, a read of PROT_NONE, a fetch
 * from a page without exec, a non-canonical address (#GP), ud2 and a divide
 * by zero; a handler that changes RIP and other registers and resumes
 * there, as HotSpot's implicit null checks and CoreCLR's managed exceptions
 * do; SIGBUS past the end of a mapped file; a fault that is blocked,
 * ignored or raised inside its own handler killing the process; stack
 * overflow onto sigaltstack in a thread (Rust's guard page check) and in
 * the main thread. Each case prints "rtpatterns: <case> ok", then
 * "rtpatterns: ok"; a failed check prints FAIL with what was seen and exits
 * 1. Runs on the host's Linux and on Burrow (make ports-smoke); the file
 * case writes in the directory named first (default /tmp). Must never leave
 * a child running or a core file behind (RLIMIT_CORE 0 in children).
 * Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md. */
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <pthread.h>
#include <setjmp.h>
#include <signal.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/resource.h>
#include <sys/wait.h>
#include <ucontext.h>
#include <unistd.h>

/* Instructions that fault, each followed by a label a handler resumes at. */
uint64_t rt_load(uint64_t *p);
void rt_store(uint64_t *p, uint64_t v);
uint64_t rt_ud2(void);
uint64_t rt_div(uint64_t n, uint64_t d);
uint64_t rt_regs(void);
extern char rt_load_end[], rt_store_end[], rt_ud2_at[], rt_ud2_end[], rt_div_at[], rt_div_end[], rt_regs_at[], rt_regs_end[];
__asm__(".text\n"
        ".globl rt_load\nrt_load:\n  mov (%rdi), %rax\n.globl rt_load_end\nrt_load_end:\n  ret\n"
        ".globl rt_store\nrt_store:\n  mov %rsi, (%rdi)\n.globl rt_store_end\nrt_store_end:\n  ret\n"
        ".globl rt_ud2\nrt_ud2:\n  xor %eax, %eax\n.globl rt_ud2_at\nrt_ud2_at:\n  ud2\n.globl rt_ud2_end\nrt_ud2_end:\n  ret\n"
        ".globl rt_div\nrt_div:\n  mov %rdi, %rax\n  xor %edx, %edx\n.globl rt_div_at\nrt_div_at:\n  div %rsi\n.globl rt_div_end\nrt_div_end:\n  ret\n"
        ".globl rt_regs\nrt_regs:\n  push %rbx\n  push %r12\n  xor %ebx, %ebx\n  xor %r12d, %r12d\n"
        ".globl rt_regs_at\nrt_regs_at:\n  ud2\n.globl rt_regs_end\nrt_regs_end:\n  lea (%rbx,%r12), %rax\n  pop %r12\n  pop %rbx\n  ret\n");

static void fail(const char *what) {
    printf("rtpatterns: FAIL %s (errno %d)\n", what, errno);
    exit(1);
}

/* What the last handler saw. */
static volatile struct {
    int sig, code;
    uint64_t addr, err, trapno, cr2, rip;
} seen;
static volatile uint64_t resume_at, set_rax;

static void record(int sig, siginfo_t *si, void *ctx) {
    ucontext_t *uc = ctx;
    greg_t *g = uc->uc_mcontext.gregs;
    seen.sig = sig;
    seen.code = si->si_code;
    seen.addr = (uint64_t)si->si_addr;
    seen.err = g[REG_ERR];
    seen.trapno = g[REG_TRAPNO];
    seen.cr2 = g[REG_CR2];
    seen.rip = g[REG_RIP];
    g[REG_RIP] = resume_at;
    g[REG_RAX] = set_rax;
}

static void on(int sig, void (*h)(int, siginfo_t *, void *), int flags) {
    struct sigaction sa;
    memset(&sa, 0, sizeof sa);
    sa.sa_sigaction = h;
    sa.sa_flags = SA_SIGINFO | flags;
    sigemptyset(&sa.sa_mask);
    if (sigaction(sig, &sa, 0) != 0) fail("sigaction");
}

/* expect checks the last fault against Linux's answer; err or cr2 ~0 is not
 * checked (cr2 after a fault other than #PF is the thread's last #PF's). */
static void expect(const char *name, int sig, int code, uint64_t addr, uint64_t err, uint64_t trapno, uint64_t cr2) {
    if (seen.sig != sig || seen.code != code || seen.addr != addr || (err != ~0ull && seen.err != err) ||
        seen.trapno != trapno || (cr2 != ~0ull && seen.cr2 != cr2)) {
        printf("rtpatterns: FAIL %s: sig %d code %d addr %#llx err %#llx trapno %llu cr2 %#llx\n", name, seen.sig,
               seen.code, (unsigned long long)seen.addr, (unsigned long long)seen.err,
               (unsigned long long)seen.trapno, (unsigned long long)seen.cr2);
        exit(1);
    }
    memset((void *)&seen, 0, sizeof seen);
    printf("rtpatterns: %s ok\n", name);
}

static void faults(void) {
    on(SIGSEGV, record, 0);
    on(SIGILL, record, 0);
    on(SIGFPE, record, 0);
    on(SIGBUS, record, 0);
    resume_at = (uint64_t)rt_load_end, set_rax = 0x1234;
    if (rt_load((uint64_t *)0x10) != 0x1234) fail("nullcheck resumed");
    expect("nullcheck", SIGSEGV, SEGV_MAPERR, 0x10, 4, 14, 0x10);
    resume_at = (uint64_t)rt_store_end;
    rt_store((uint64_t *)0x18, 1);
    expect("null-store", SIGSEGV, SEGV_MAPERR, 0x18, 6, 14, 0x18);
    uint64_t *ro = mmap(0, 4096, PROT_READ, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
    if (ro == MAP_FAILED) fail("mmap ro");
    if (rt_load(ro) != 0) fail("read ro");
    resume_at = (uint64_t)rt_store_end;
    rt_store(ro + 1, 1);
    expect("readonly-store", SIGSEGV, SEGV_ACCERR, (uint64_t)(ro + 1), 7, 14, (uint64_t)(ro + 1));
    if (mprotect(ro, 4096, PROT_NONE) != 0) fail("mprotect none");
    resume_at = (uint64_t)rt_load_end;
    rt_load(ro + 2);
    expect("prot-none", SIGSEGV, SEGV_ACCERR, (uint64_t)(ro + 2), 4, 14, (uint64_t)(ro + 2));
    unsigned char *nx = mmap(0, 4096, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
    if (nx == MAP_FAILED) fail("mmap nx");
    nx[0] = 0xc3; /* ret: never run, the fetch faults */
    resume_at = (uint64_t)rt_load_end; /* the handler "returns" from the call */
    {
        uint64_t (*f)(void) = (uint64_t (*)(void))nx;
        __asm__ volatile("" ::: "memory");
        set_rax = 7;
        /* a call pushes the return address; resuming at rt_load_end's ret pops it */
        if (f() != 7) fail("nx resumed");
    }
    expect("no-exec", SIGSEGV, SEGV_ACCERR, (uint64_t)nx, 0x15, 14, (uint64_t)nx);
    resume_at = (uint64_t)rt_load_end, set_rax = 0;
    rt_load((uint64_t *)0x8000000000000000ull);
    expect("non-canonical", SIGSEGV, SI_KERNEL, 0, 0, 13, ~0ull);
    resume_at = (uint64_t)rt_ud2_end, set_rax = 5;
    if (rt_ud2() != 5) fail("ud2 resumed");
    expect("ud2", SIGILL, ILL_ILLOPN, (uint64_t)rt_ud2_at, 0, 6, ~0ull);
    resume_at = (uint64_t)rt_div_end, set_rax = 9;
    if (rt_div(1, 0) != 9) fail("div resumed");
    expect("divide", SIGFPE, FPE_INTDIV, (uint64_t)rt_div_at, 0, 0, ~0ull);
    munmap(ro, 4096);
    munmap(nx, 4096);
}

/* regs: a handler sets RBX and R12 and moves RIP on; rt_regs returns their sum. */
static void set_regs(int sig, siginfo_t *si, void *ctx) {
    (void)sig, (void)si;
    greg_t *g = ((ucontext_t *)ctx)->uc_mcontext.gregs;
    if ((uint64_t)g[REG_RIP] != (uint64_t)rt_regs_at) return;
    g[REG_RBX] = 40;
    g[REG_R12] = 2;
    g[REG_RIP] = (greg_t)rt_regs_end;
}

static void regs(void) {
    on(SIGILL, set_regs, 0);
    if (rt_regs() != 42) fail("registers set by the handler");
    printf("rtpatterns: handler-registers ok\n");
}

static void sigbus(const char *dir) {
    char path[256];
    snprintf(path, sizeof path, "%s/rtpatterns.bus", dir);
    int fd = open(path, O_RDWR | O_CREAT | O_TRUNC, 0600);
    if (fd < 0) fail("open bus file");
    if (write(fd, "0123456789", 10) != 10) fail("write bus file");
    uint64_t *m = mmap(0, 8192, PROT_READ, MAP_PRIVATE, fd, 0);
    if (m == MAP_FAILED) fail("mmap bus file");
    close(fd);
    unlink(path);
    if (rt_load(m + 100) != 0) fail("zero after the end in the last page");
    on(SIGBUS, record, 0);
    resume_at = (uint64_t)rt_load_end, set_rax = 3;
    if (rt_load(m + 512) != 3) fail("bus resumed");
    expect("past-eof", SIGBUS, BUS_ADRERR, (uint64_t)(m + 512), 4, 14, (uint64_t)(m + 512));
    munmap(m, 8192);
}

/* dies runs f in a child and wants it killed by sig. */
static void dies(const char *name, void (*f)(void), int sig) {
    fflush(stdout);
    pid_t pid = fork();
    if (pid < 0) fail("fork");
    if (pid == 0) {
        struct rlimit no = {0, 0};
        setrlimit(RLIMIT_CORE, &no);
        f();
        _exit(0);
    }
    int st;
    if (waitpid(pid, &st, 0) != pid) fail("waitpid");
    if (!WIFSIGNALED(st) || WTERMSIG(st) != sig) {
        printf("rtpatterns: FAIL %s: status %#x\n", name, st);
        exit(1);
    }
    printf("rtpatterns: %s ok\n", name);
}

static void blocked_fault(void) {
    on(SIGSEGV, record, 0);
    sigset_t s;
    sigemptyset(&s);
    sigaddset(&s, SIGSEGV);
    sigprocmask(SIG_BLOCK, &s, 0);
    rt_load((uint64_t *)0x10);
}

static void ignored_fault(void) {
    signal(SIGSEGV, SIG_IGN);
    rt_load((uint64_t *)0x10);
}

static void fault_again(int sig, siginfo_t *si, void *ctx) {
    (void)sig, (void)si, (void)ctx;
    rt_load((uint64_t *)0x20);
}

static void nested_fault(void) {
    on(SIGSEGV, fault_again, 0);
    rt_load((uint64_t *)0x10);
}

/* Overflow: recursion until the guard, the handler on the alternate stack. */
static sigjmp_buf overflow_jmp;
static volatile uint64_t guard_lo, guard_hi, alt_lo, alt_hi;
static volatile int overflow_ok, overflow_code;

static void overflow_handler(int sig, siginfo_t *si, void *ctx) {
    (void)ctx;
    volatile char here;
    uint64_t a = (uint64_t)si->si_addr, h = (uint64_t)&here;
    overflow_code = si->si_code;
    overflow_ok = sig == SIGSEGV && h >= alt_lo && h < alt_hi && (guard_hi == 0 || (a >= guard_lo && a < guard_hi));
    siglongjmp(overflow_jmp, 1);
}

#pragma GCC diagnostic ignored "-Winfinite-recursion"
static int deep(int n) {
    volatile char pad[512];
    pad[0] = (char)n;
    return deep(n + 1) + pad[0];
}

static void overflow_setup(void) {
    static __thread char *alt;
    if (!alt) alt = malloc(64 << 10);
    stack_t ss = {.ss_sp = alt, .ss_size = 64 << 10};
    if (sigaltstack(&ss, 0) != 0) fail("sigaltstack");
    alt_lo = (uint64_t)alt, alt_hi = (uint64_t)alt + (64 << 10);
    on(SIGSEGV, overflow_handler, SA_ONSTACK);
}

static void *overflow_thread(void *arg) {
    (void)arg;
    pthread_attr_t at;
    void *base;
    size_t size, guard;
    if (pthread_getattr_np(pthread_self(), &at) != 0) fail("pthread_getattr_np");
    pthread_attr_getstack(&at, &base, &size);
    pthread_attr_getguardsize(&at, &guard);
    pthread_attr_destroy(&at);
    guard_lo = (uint64_t)base - guard, guard_hi = (uint64_t)base;
    overflow_setup();
    if (sigsetjmp(overflow_jmp, 1) == 0) deep(0);
    return 0;
}

static void overflow(void) {
    pthread_attr_t at;
    pthread_attr_init(&at);
    pthread_attr_setstacksize(&at, 256 << 10);
    pthread_attr_setguardsize(&at, 4096);
    pthread_t t;
    if (pthread_create(&t, &at, overflow_thread, 0) != 0) fail("pthread_create");
    pthread_join(t, 0);
    if (!overflow_ok || overflow_code != SEGV_ACCERR) {
        printf("rtpatterns: FAIL thread-overflow: ok %d code %d guard %#llx..%#llx\n", overflow_ok, overflow_code,
               (unsigned long long)guard_lo, (unsigned long long)guard_hi);
        exit(1);
    }
    printf("rtpatterns: thread-overflow ok\n");
    guard_lo = guard_hi = 0, overflow_ok = 0;
    overflow_setup();
    if (sigsetjmp(overflow_jmp, 1) == 0) deep(0);
    if (!overflow_ok || overflow_code != SEGV_MAPERR) {
        printf("rtpatterns: FAIL main-overflow: ok %d code %d\n", overflow_ok, overflow_code);
        exit(1);
    }
    printf("rtpatterns: main-overflow ok\n");
}

int main(int argc, char **argv) {
    const char *dir = argc > 1 ? argv[1] : "/tmp";
    setvbuf(stdout, 0, _IOLBF, 0);
    faults();
    regs();
    sigbus(dir);
    dies("blocked-fault", blocked_fault, SIGSEGV);
    dies("ignored-fault", ignored_fault, SIGSEGV);
    dies("nested-fault", nested_fault, SIGSEGV);
    overflow();
    printf("rtpatterns: ok\n");
    return 0;
}
