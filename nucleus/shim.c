/* shim.c - the Linux x86-64 syscall subset the Go runtime needs (census:
 * docs/01-research/GO_RUNTIME_SYSCALL_CENSUS.md, tests/regression/census-go1.27.txt).
 *
 * Table-driven: one small function per syscall (shim_*.c); adding one =
 * adding a row (Open/Closed). Unknown numbers are logged ONCE ("census on
 * failure") and return -ENOSYS: after a Go upgrade, boot and read the log.
 * Numbers and errno values are Linux's, so musl user programs (W9) reuse
 * the table. */
#include "vdso.h"
#include "pat.h"
#include "acpi.h"
#include "shim.h"
#include "boot.h"
#include "io.h"
#include "gdt.h"
#include "errno.h"
#include "cpu.h"
#include "kprintf.h"
#include "nulog.h"
#include "panic.h"
#include "percpu.h"
#include "irq.h"
#include "vmm.h"
#include "uspace.h"
#include "uthread.h"
#include "debugregs.h"
#include "cgcalls.h"
#include "frames.h"
#include "time.h"
#include "cputime.h"
#include "sched.h"
#include "lib_string.h"

#define MSR_STAR   0xC0000081u
#define MSR_LSTAR  0xC0000082u
#define MSR_FMASK  0xC0000084u
#define EFER_SCE   (1ull << 0)
#define FMASK_BITS 0x40700ull          /* AC | DF | IF | TF cleared on entry */

static const sys_fn g_table[SYS_MAX] = {
    [SYS_read] = sys_read,               [SYS_write] = sys_write,
    [SYS_close] = sys_close,             [SYS_getpid] = sys_getpid,
    [SYS_pread64] = sys_pread64,
    [SYS_gettid] = sys_gettid,           [SYS_madvise] = sys_madvise,
    [SYS_rt_sigaction] = sys_rt_sigaction, [SYS_rt_sigprocmask] = sys_rt_sigprocmask,
    [SYS_sigaltstack] = sys_sigaltstack, [SYS_fcntl] = sys_fcntl,
    [SYS_openat] = sys_openat,           [SYS_getrlimit] = sys_getrlimit,
    [SYS_prlimit64] = sys_prlimit64,     [SYS_sched_getaffinity] = sys_sched_getaffinity,
    [SYS_arch_prctl] = sys_arch_prctl,   [SYS_clock_gettime] = sys_clock_gettime,
    [SYS_getrandom] = sys_getrandom,     [SYS_exit_group] = sys_exit_group,
    [SYS_mmap] = sys_mmap,               [SYS_munmap] = sys_munmap,
    [SYS_sched_yield] = sys_sched_yield, [SYS_nanosleep] = sys_nanosleep,
    [SYS_clone] = sys_clone,             [SYS_exit] = sys_exit,
    [SYS_futex] = sys_futex,
    [SYS_eventfd2] = sys_eventfd2,       [SYS_epoll_create1] = sys_epoll_create1,
    [SYS_epoll_ctl] = sys_epoll_ctl,     [SYS_epoll_pwait] = sys_epoll_pwait,
    /* tgkill would be async preemption (SIGURG); GODEBUG=asyncpreemptoff=1
     * means it should never come, so leaving it out makes the census shout. */
};

static uint8_t g_reported[SYS_MAX];
static uint64_t g_reported_big[32];      /* numbers >= SYS_MAX already logged */
static uint64_t g_reports;

uint64_t shim_unknown_reports(void);
uint64_t shim_unknown_reports(void) { return g_reports; }

/* 1 the first time nr is seen (so it gets logged), 0 after that. */
static int first_report(uint64_t nr) {
    if (nr < SYS_MAX) {
        if (g_reported[nr]) return 0;
        g_reported[nr] = 1;
        return 1;
    }
    for (unsigned i = 0; i < sizeof g_reported_big / sizeof g_reported_big[0]; i++) {
        if (g_reported_big[i] == nr + 1) return 0;          /* stored +1: 0 = empty slot */
        if (g_reported_big[i] == 0) { g_reported_big[i] = nr + 1; return 1; }
    }
    return 1;                                               /* list full: keep logging */
}

/* Nucleus-private calls (docs/02-architecture/NUCLEUS_ABI.md), 0x1000-0x1FFF. */
static long nu_physmap_base(struct syscall_frame *f) { (void)f; return (long)boot_info()->physmap_base; }
static long nu_debug_exit(struct syscall_frame *f) {
    kprintf("[shim] nu_debug_exit(%llx)\n", (unsigned long long)SYSARG0(f));
    qemu_exit((uint8_t)SYSARG0(f));    /* ends a QEMU test run; a no-op without the device */
    if (SYSARG0(f) == 0x10) acpi_poweroff();   /* W20-S04: still here? no test device: turn it off */
    return 0;
}
/* Blocks this thread (and only it) until the ISA line fires: ADR-0005. */
static long nu_irq_wait(struct syscall_frame *f) { return irq_wait(SYSARG0(f)); }
static long nu_irq_ack(struct syscall_frame *f)  { return irq_ack(SYSARG0(f)); }
/* W27-S01: an MSI line; its message into out[0] (address) and out[1] (data). */
static long nu_irq_alloc_msi(struct syscall_frame *f) {
    uint64_t *out = (uint64_t *)SYSARG0(f), addr;
    uint32_t data;
    long line = irq_alloc_msi(&addr, &data);
    if (line >= 0) { out[0] = addr; out[1] = data; }
    return line;
}
static long nu_irq_route(struct syscall_frame *f) { return irq_route(SYSARG0(f)); }
/* W28-S04: restart the machine, trying each way from the one named (0 the
 * FADT's reset register, 1 port 0xCF9, 2 the 8042, 3 a triple fault). */
static long nu_reset(struct syscall_frame *f) { acpi_reset((uint32_t)SYSARG0(f)); }
/* boot_info v2 into a Go buffer (same address space, trusted caller). */
static long nu_bootinfo(struct syscall_frame *f) {
    uint64_t n = SYSARG1(f) < sizeof(struct boot_info) ? SYSARG1(f) : sizeof(struct boot_info);
    memcpy((void *)SYSARG0(f), boot_info(), n);
    return (long)n;
}

/* Memory figures for sysinfo(2) (W14-S03): {total, free} bytes of RAM the
 * frame allocator manages. */
static long nu_mem_info(struct syscall_frame *f) {
    uint64_t *out = (uint64_t *)SYSARG0(f);
    out[0] = frames_total_count() * 4096;
    out[1] = frames_free_count() * 4096;
    return 16;
}

/* Wall time from the CMOS clock (W14-S04): unix nanoseconds now. */
static long nu_set_realtime(struct syscall_frame *f) { time_set_realtime_ns(SYSARG0(f)); return 0; }

/* Device memory for a Go driver (a PCI BAR, a framebuffer): NX, at physmap
 * + pa, uncached or (NU_MMIO_WC, W21-S04) write-combining; -EEXIST if it is
 * mapped already with the other type. */
#define MMIO_MAX_BYTES (256ull << 20)
#define PHYS_LIMIT     (1ull << 46)
#define NU_MMIO_WC     1u
static long nu_mmio_map(struct syscall_frame *f) {
    uint64_t pa = SYSARG0(f), len = SYSARG1(f), flags = SYSARG2(f);
    if (len == 0 || len > MMIO_MAX_BYTES || pa >= PHYS_LIMIT || len > PHYS_LIMIT - pa) return -EINVAL;
    if (flags & ~(uint64_t)NU_MMIO_WC) return -EINVAL;
    uint64_t lo = pa & ~0xFFFull, hi = (pa + len + 0xFFF) & ~0xFFFull;
    void *va;
    if (vm_map_mmio_type(lo, hi - lo, flags & NU_MMIO_WC ? pat_wc_flags() : PTE_PCD | PTE_PWT, &va) != 0)
        return -EEXIST;
    return (long)(boot_info()->physmap_base + pa);
}

/* User address spaces (uspace.c): thin wrappers, the checks live there. */
static long nu_as_create(struct syscall_frame *f)    { (void)f; return uspace_create(); }
static long nu_as_map(struct syscall_frame *f) {
    return uspace_map(SYSARG0(f), SYSARG1(f), SYSARG2(f), SYSARG3(f), SYSARG4(f));
}
static long nu_as_unmap(struct syscall_frame *f)     { return uspace_unmap(SYSARG0(f), SYSARG1(f), SYSARG2(f)); }
static long nu_as_translate(struct syscall_frame *f) { return uspace_translate(SYSARG0(f), SYSARG1(f)); }
static long nu_as_destroy(struct syscall_frame *f)   { return uspace_destroy(SYSARG0(f)); }
static long nu_as_barrier(struct syscall_frame *f)   { return uspace_barrier(SYSARG0(f)); }   /* W44-S03 */

/* W44-S04: the CPU thread tid last ran on (getcpu): for a thread waiting on
 * Go, the one whose gate it entered. -ESRCH for no thread. */
static long nu_uthread_cpu(struct syscall_frame *f) {
    uint64_t fl = irq_save();
    struct thread *t = thread_find((uint32_t)SYSARG0(f));
    long cpu = t ? (long)t->cpu : -ESRCH;
    irq_restore(fl);
    return cpu;
}
static long nu_as_protect(struct syscall_frame *f) {
    return uspace_protect(SYSARG0(f), SYSARG1(f), SYSARG2(f), SYSARG3(f));
}
static long nu_as_map_batch(struct syscall_frame *f) {
    return uspace_map_batch(SYSARG0(f), (const struct uspace_map_entry *)SYSARG1(f), SYSARG2(f));
}
static long nu_page_alloc(struct syscall_frame *f)   { return uspace_page_alloc(SYSARG0(f), SYSARG1(f)); }
static long nu_page_free(struct syscall_frame *f)    { return uspace_page_free(SYSARG0(f), SYSARG1(f)); }

static long nu_as_quickfill(struct syscall_frame *f) { return uspace_quickfill(SYSARG0(f), SYSARG1(f), SYSARG2(f)); }

/* User threads and their requests (uthread.c). */
static long nu_uthread_create(struct syscall_frame *f) {
    return uthread_create(SYSARG0(f), SYSARG1(f), SYSARG2(f), SYSARG3(f));
}
static long nu_syscall_wait(struct syscall_frame *f)   { return uthread_wait((uint64_t *)SYSARG0(f), SYSARG1(f)); }
static long nu_syscall_kick(struct syscall_frame *f)   { (void)f; return uthread_wait_kick(); }
static long nu_syscall_reply(struct syscall_frame *f)  { return uthread_reply(SYSARG0(f), (long)SYSARG1(f)); }
/* nu_klog_read (W51-S03): up to arg2 bytes of the nucleus's kept lines from
 * offset arg0 into arg1; the count (0 at the end). */
static long nu_klog_read(struct syscall_frame *f) {
    extern struct nulog g_nulog;
    return (long)nulog_read(&g_nulog, SYSARG0(f), (char *)SYSARG1(f), SYSARG2(f));
}
static long nu_lattrace(struct syscall_frame *f)       { return uthread_lattrace(SYSARG0(f), SYSARG1(f), (uint64_t *)SYSARG2(f)); }
static long nu_vdso(struct syscall_frame *f)           { return vdso_info((uint64_t *)SYSARG0(f)); }
/* W25-S03: answer one request and wait for the next in one crossing. */
static long nu_syscall_reply_wait(struct syscall_frame *f) {
    uthread_reply(SYSARG0(f), (long)SYSARG1(f));   /* -ESRCH: it was killed meanwhile; wait on */
    return uthread_wait((uint64_t *)SYSARG2(f), SYSARG3(f));
}
static long nu_uthread_kill(struct syscall_frame *f)   { return uthread_kill(SYSARG0(f)); }
static long nu_uthread_set_fs(struct syscall_frame *f) { return uthread_set_fs(SYSARG0(f), SYSARG1(f)); }
static long nu_uthread_regs(struct syscall_frame *f) {
    return uthread_regs(SYSARG0(f), (struct uregs *)SYSARG1(f), SYSARG2(f) != 0);
}
static long nu_uthread_xstate(struct syscall_frame *f) {   /* W35-S02 */
    return uthread_xstate(SYSARG0(f), (uint8_t *)SYSARG1(f), SYSARG2(f) != 0);
}
static long nu_uthread_debugregs(struct syscall_frame *f) {   /* W35-S06 */
    return uthread_debugregs(SYSARG0(f), (uint64_t *)SYSARG1(f), SYSARG2(f) != 0);
}
static long nu_cgroup_set(struct syscall_frame *f) {
    return cgroup_set((uint32_t)SYSARG0(f), (uint32_t)SYSARG1(f), (int64_t)SYSARG2(f), SYSARG3(f));
}
static long nu_cgroup_move(struct syscall_frame *f) { return cgroup_move((uint32_t)SYSARG0(f), (uint32_t)SYSARG1(f)); }
static long nu_cgroup_destroy(struct syscall_frame *f) { return cgroup_destroy((uint32_t)SYSARG0(f)); }
static long nu_cgroup_stat(struct syscall_frame *f) { return cgroup_stat((uint32_t)SYSARG0(f), (uint64_t *)SYSARG1(f)); }
static long nu_uthread_create_from(struct syscall_frame *f) {
    return uthread_create_from(SYSARG0(f), (const struct uregs *)SYSARG1(f));
}
static long nu_uthread_set_space(struct syscall_frame *f) { return uthread_set_space(SYSARG0(f), SYSARG1(f)); }
static long nu_uthread_interrupt(struct syscall_frame *f) { return uthread_interrupt(SYSARG0(f)); }

/* CPU time (W23-S02): thread tid's {user, kernel} nanoseconds, 16 bytes. */
static long nu_thread_times(struct syscall_frame *f) {
    uint64_t user = 0, sys = 0, fl = irq_save();
    struct thread *t = thread_find((uint32_t)SYSARG0(f));
    if (t) cputime_thread(t, &user, &sys);
    irq_restore(fl);
    if (!t) return -ESRCH;
    uint64_t *out = (uint64_t *)SYSARG1(f);
    out[0] = user;
    out[1] = sys;
    return 16;
}

/* Every online CPU's {user, kernel, idle, switches}, at most max of them:
 * the count written. */
static long nu_cpu_times(struct syscall_frame *f) {
    struct cputime_cpu c[SMP_MAX_CPUS];
    uint32_t n = cputime_cpus(c, SYSARG1(f) < SMP_MAX_CPUS ? (uint32_t)SYSARG1(f) : SMP_MAX_CPUS);
    memcpy((void *)SYSARG0(f), c, n * sizeof c[0]);
    return n;
}

static const sys_fn g_nu_table[] = {
    [NU_irq_wait - NU_BASE] = nu_irq_wait,
    [NU_irq_ack - NU_BASE] = nu_irq_ack,
    [NU_irq_alloc_msi - NU_BASE] = nu_irq_alloc_msi,
    [NU_irq_route - NU_BASE] = nu_irq_route,
    [NU_reset - NU_BASE] = nu_reset,
    [NU_uthread_xstate - NU_BASE] = nu_uthread_xstate,
    [NU_uthread_debugregs - NU_BASE] = nu_uthread_debugregs,
    [NU_cgroup_set - NU_BASE] = nu_cgroup_set,         /* W39-S05, cgcalls.c */
    [NU_cgroup_move - NU_BASE] = nu_cgroup_move,
    [NU_cgroup_destroy - NU_BASE] = nu_cgroup_destroy,
    [NU_cgroup_stat - NU_BASE] = nu_cgroup_stat,
    [NU_as_barrier - NU_BASE] = nu_as_barrier,
    [NU_uthread_cpu - NU_BASE] = nu_uthread_cpu,
    [NU_klog_read - NU_BASE] = nu_klog_read,
    [NU_as_quickfill - NU_BASE] = nu_as_quickfill,
    [NU_bootinfo - NU_BASE] = nu_bootinfo,
    [NU_mmio_map - NU_BASE] = nu_mmio_map,
    [NU_mem_info - NU_BASE] = nu_mem_info,
    [NU_set_realtime - NU_BASE] = nu_set_realtime,
    [NU_physmap_base - NU_BASE] = nu_physmap_base,
    [NU_debug_exit - NU_BASE] = nu_debug_exit,
    [NU_as_create - NU_BASE] = nu_as_create,
    [NU_as_map - NU_BASE] = nu_as_map,
    [NU_as_unmap - NU_BASE] = nu_as_unmap,
    [NU_as_translate - NU_BASE] = nu_as_translate,
    [NU_page_alloc - NU_BASE] = nu_page_alloc,
    [NU_page_free - NU_BASE] = nu_page_free,
    [NU_as_destroy - NU_BASE] = nu_as_destroy,
    [NU_as_protect - NU_BASE] = nu_as_protect,
    [NU_as_map_batch - NU_BASE] = nu_as_map_batch,
    [NU_uthread_create - NU_BASE] = nu_uthread_create,
    [NU_syscall_wait - NU_BASE] = nu_syscall_wait,
    [NU_syscall_reply - NU_BASE] = nu_syscall_reply,
    [NU_uthread_kill - NU_BASE] = nu_uthread_kill,
    [NU_uthread_set_fs - NU_BASE] = nu_uthread_set_fs,
    [NU_uthread_regs - NU_BASE] = nu_uthread_regs,
    [NU_uthread_create_from - NU_BASE] = nu_uthread_create_from,
    [NU_uthread_set_space - NU_BASE] = nu_uthread_set_space,
    [NU_uthread_interrupt - NU_BASE] = nu_uthread_interrupt,
    [NU_thread_times - NU_BASE] = nu_thread_times,
    [NU_cpu_times - NU_BASE] = nu_cpu_times,
    [NU_lattrace - NU_BASE] = nu_lattrace,
    [NU_vdso - NU_BASE] = nu_vdso,
    [NU_syscall_reply_wait - NU_BASE] = nu_syscall_reply_wait,
    [NU_syscall_kick - NU_BASE] = nu_syscall_kick,
};

long nu_syscall_dispatch(struct syscall_frame *f) {
    uint64_t nr = f->nr;
    uthread_lat_go_call(nr);   /* W25-S03: counted only while a user call is traced */
    if (nr < SYS_MAX && g_table[nr]) return g_table[nr](f);
    if (nr >= NU_BASE && nr - NU_BASE < sizeof g_nu_table / sizeof g_nu_table[0] && g_nu_table[nr - NU_BASE])
        return g_nu_table[nr - NU_BASE](f);
    if (first_report(nr)) {
        g_reports++;
        kprintf("[shim] UNIMPLEMENTED syscall %llu rip=%llx args=%llx %llx %llx %llx\n",
                (unsigned long long)nr, (unsigned long long)f->rip,
                (unsigned long long)SYSARG0(f), (unsigned long long)SYSARG1(f),
                (unsigned long long)SYSARG2(f), (unsigned long long)SYSARG3(f));
    }
    return -ENOSYS;
}

void syscall_bad_caller(uint64_t rip);   /* syscall.asm */
void syscall_bad_caller(uint64_t rip) {
    panic("SYSCALL on the kernel CR3 from rip=%llx: neither Go kernel nor nucleus text",
          (unsigned long long)rip);
}

extern void syscall_entry_kernel(void), syscall_entry_user(void);

/* syscall.asm compares CR3 with this: anything else is a user thread. */
uint64_t g_kernel_cr3;

/* This CPU's SYSCALL MSRs; LSTAR starts at the kernel entry (sched.c
 * switches it to the user entry for user threads, ADR-0011). */
void syscall_cpu_init(void) {
    wrmsr(MSR_EFER, rdmsr(MSR_EFER) | EFER_SCE);
    wrmsr(MSR_STAR, ((uint64_t)SEL_UCODE32 << 48) | ((uint64_t)SEL_KCODE << 32));
    wrmsr(MSR_LSTAR, (uint64_t)(uintptr_t)syscall_entry_kernel);
    wrmsr(MSR_FMASK, FMASK_BITS);
    this_cpu()->lstar_user = 0;
}

void syscall_set_entry(int user) {
    wrmsr(MSR_LSTAR, (uint64_t)(uintptr_t)(user ? syscall_entry_user : syscall_entry_kernel));
    this_cpu()->lstar_user = user;
}

void syscall_init(void) {
    g_kernel_cr3 = vmm_kernel()->pt.root;
    syscall_cpu_init();
    kprintf("[nucleus] syscall gate ok (lstar=%p)\n", (void *)syscall_entry_kernel);
}
