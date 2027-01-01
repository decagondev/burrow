#include "ktest.h"
#include "kprintf.h"
#include "lib_string.h"
#include "panic.h"
#include "io.h"
#include "boot.h"

struct ktest { const char *name; int (*fn)(void); };

static const struct ktest g_tests[] = {
    { "trap_ud_fixup",      kt_trap_ud_fixup },
    { "trap_gp_fixup",      kt_trap_gp_fixup },
    { "trap_pf_fixup",      kt_trap_pf_fixup },
    { "trap_unhandled_ud",  kt_trap_unhandled_ud },
    { "pmm_alloc_all_free_all", kt_pmm_alloc_all_free_all },
    { "vmm_map_write_unmap", kt_vmm_map_write_unmap },
    { "vmm_protect_readonly", kt_vmm_protect_readonly },
    { "vmm_kernel_wx",      kt_vmm_kernel_wx },
    { "smap_smep_user_page", kt_smap_smep_user_page },
    { "nx_kernel_data",     kt_nx_kernel_data },
    { "vm_reserve_commit",  kt_vm_reserve_commit },
    { "vm_reserve_hint",    kt_vm_reserve_hint },
    { "lapic_self_ipi",     kt_lapic_self_ipi },
    { "time_tick_rate",     kt_time_tick_rate },
    { "irq_wait_pit",       kt_irq_wait_pit },
    { "irq_pending_before_wait", kt_irq_pending_before_wait },
    { "irq_masked_until_ack", kt_irq_masked_until_ack },
    { "irq_syscall",        kt_irq_syscall },
    { "irq_ioapic_routes",  kt_irq_ioapic_routes },
    { "irq_msi_self",       kt_irq_msi_self },
    { "sched_ping_pong",    kt_sched_ping_pong },
    { "sched_preempts",     kt_sched_preempts },
    { "sched_sleep_and_fs_base", kt_sched_sleep_and_fs_base },
    { "sched_stack_guard",  kt_sched_stack_guard },
    { "sse_state_per_thread", kt_sse_state_per_thread },
    { "avx_state_per_thread", kt_avx_state_per_thread },
    { "bug0023_join_twice", kt_bug0023_join_twice },
    { "bug0050_many_threads", kt_bug0050_many_threads },
    { "bug0050_many_spaces", kt_bug0050_many_spaces },
    { "bug0156_thousands_of_threads", kt_bug0156_thousands_of_threads },
    { "bug0060_regs_of_a_killed_thread", kt_bug0060_regs_of_a_killed_thread },
    { "bug0245_user_gs_base", kt_bug0245_user_gs_base },
    { "quickfill_walks", kt_quickfill_walks },
    { "quickfill_sparse", kt_quickfill_sparse },
    { "quickfill_asks_go", kt_quickfill_asks_go },
    { "quickfill_beside_unmap", kt_quickfill_beside_unmap },
    { "quickfutex", kt_quickfutex },
    { "bug0153_second_kill_waits_for_the_count", kt_bug0153_second_kill_waits_for_the_count },
    { "uthread_xstate",     kt_uthread_xstate },
    { "uthread_int3",       kt_uthread_int3 },
    { "uthread_start_held", kt_uthread_start_held },
    { "uthread_debugregs",  kt_uthread_debugregs },
    { "spinlock_counter",   kt_spinlock_counter },
    { "futex_ping_pong",    kt_futex_ping_pong },
    { "futex_timeout_and_eagain", kt_futex_timeout_and_eagain },
    { "bug0053_kprint_guard_waits", kt_bug0053_kprint_guard_waits },
    { "syscall_getpid",     kt_syscall_getpid },
    { "syscall_write",      kt_syscall_write },
    { "shim_unknown_once",  kt_shim_unknown_once },
    { "shim_sigaction_kept", kt_shim_sigaction_kept },
    { "madvise_dontneed_zeroes", kt_madvise_dontneed_zeroes },
    { "madvise_returns_frames", kt_madvise_returns_frames },
    { "bug0061_reserve_scales", kt_bug0061_reserve_scales },
    { "bug0059_wake_runs_at_next_tick", kt_bug0059_wake_runs_at_next_tick },
    { "bug0059_woken_never_starve", kt_bug0059_woken_never_starve },
    { "bug0273_boost_is_one_slice", kt_bug0273_boost_is_one_slice },
    { "bug0346_short_naps", kt_bug0346_short_naps },
    { "bug0347_kick", kt_bug0347_kick },
    { "bug0027_fault_in_present", kt_bug0027_fault_in_present },
    { "pat_wc_mapping",     kt_pat_wc_mapping },
    { "screen_gop_text",    kt_screen_gop_text },
    { "smp_pat_everywhere", kt_smp_pat_everywhere },
    { "bug0064_spinlock_in_order", kt_bug0064_spinlock_in_order },
    { "nu_bootinfo_mmio",   kt_nu_bootinfo_mmio },
    { "nu_mem_info",        kt_nu_mem_info },
    { "nu_set_realtime",    kt_nu_set_realtime },
    { "uspace_map_translate", kt_uspace_map_translate },
    { "uspace_protect_batch", kt_uspace_protect_batch },
    { "uspace_kernel_half_shared", kt_uspace_kernel_half_shared },
    { "bug0243_page_below_limit", kt_bug0243_page_below_limit },
    { "uspace_barrier",     kt_uspace_barrier },
    { "uthread_cpu",        kt_uthread_cpu },
    { "uthread_syscalls",   kt_uthread_syscalls },
    { "uthread_faults",     kt_uthread_faults },
    { "uthread_preempt_kill", kt_uthread_preempt_kill },
    { "uthread_noncanonical_return", kt_uthread_noncanonical_return },
    { "uthread_fs_base",    kt_uthread_fs_base },
    { "uthread_regs",       kt_uthread_regs },
    { "uthread_fault_resumes", kt_uthread_fault_resumes },
    { "uthread_interrupt",  kt_uthread_interrupt },
    { "uthread_fork_exec",  kt_uthread_fork_exec },
    { "uthread_gs_reload",  kt_uthread_gs_reload },     /* W20-S05 */
    { "cputime",            kt_cputime },               /* W23-S02 */
    { "smp_cpus_online",    kt_smp_cpus_online },
    { "smp_percpu",         kt_smp_percpu },
    { "smp_spin_counter",   kt_smp_spin_counter },
    { "smp_broken_trampoline", kt_smp_broken_trampoline },
    { "smp_threads_everywhere", kt_smp_threads_everywhere },
    { "smp_futex_ping_pong", kt_smp_futex_ping_pong },
    { "smp_migration",      kt_smp_migration },
    { "smp_shootdown_protect", kt_smp_shootdown_protect },
    { "smp_shootdown_unmap", kt_smp_shootdown_unmap },
    { "bug0067_pinned_thread_stays", kt_bug0067_pinned_thread_stays },
    { "bug0203_wake_while_busy", kt_bug0203_wake_while_busy },
    { "smp_user_threads_everywhere", kt_smp_user_threads_everywhere },
    { "smt_topology",       kt_smt_topology },
    { "cgsched_weights",    kt_cgsched_weights },   /* W39-S05 */
    { "cgsched_quota",      kt_cgsched_quota },
    { "cgsched_calls",      kt_cgsched_calls },
    { "smt_busy_threads_spread", kt_smt_busy_threads_spread },
};

static const char *g_current;

void ktest_fail(const char *file, int line, const char *what) {
    kprintf("[ktest] %s FAIL: %s:%d: %s\n", g_current, file, line, what);
}

static const struct ktest *find(const char *name, uint64_t len) {
    for (unsigned i = 0; i < sizeof g_tests / sizeof g_tests[0]; i++)
        if (strlen(g_tests[i].name) == len && memcmp(g_tests[i].name, name, len) == 0) return &g_tests[i];
    return 0;
}

static int is_space(char c) { return c == ' ' || c == '\t' || c == '\n' || c == '\r'; }

int ktest_listed(const char *name) {
    const struct boot_module *m = boot_module_find("ktest");
    if (!m) return 0;
    const char *text = phys_to_virt(m->phys_start);
    uint64_t n = strlen(name);
    for (uint64_t i = 0; i + n <= m->size_bytes; i++)
        if ((i == 0 || is_space(text[i - 1])) && memcmp(text + i, name, n) == 0
            && (i + n == m->size_bytes || is_space(text[i + n])))
            return 1;
    return 0;
}

void ktest_run(const char *text, uint64_t len) {
    unsigned passed = 0;
    for (uint64_t i = 0; i < len;) {
        while (i < len && is_space(text[i])) i++;
        uint64_t start = i;
        while (i < len && !is_space(text[i])) i++;
        if (i == start) break;
        if (text[start] == '#') {                       /* comment to end of line */
            while (i < len && text[i] != '\n') i++;
            continue;
        }
        const struct ktest *t = find(text + start, i - start);
        if (!t) {                                       /* kprintf has no %.*s */
            kprintf("[ktest] unknown test '");
            for (uint64_t k = start; k < i; k++) kprintf("%c", text[k]);
            kprintf("'\n");
            panic("unknown ktest name");
        }
        g_current = t->name;
        if (t->fn() != 0) panic("ktest %s failed", t->name);
        kprintf("[ktest] %s ok\n", t->name);
        passed++;
    }
    kprintf("[ktest] %u passed\n", passed);
    kprintf("BURROW:KTEST:OK\n");
    qemu_exit(QEMU_EXIT_SUCCESS);
    cpu_halt_forever();
}
