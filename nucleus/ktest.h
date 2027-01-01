/* ktest.h - in-kernel tests for what the host cannot test (real traps, page
 * tables, timers, threads). A "ktest" boot module (a text file on the disk
 * image, tests/ktest/<suite>.txt) names the tests to run, whitespace
 * separated. Each prints "[ktest] <name> ok"; any failure panics, so a suite
 * either ends with BURROW:KTEST:OK (exit 33) or stops loudly (exit 35).
 *
 * Adding a test: write `int kt_<name>(void)` returning 0 in a ktest_*.c
 * file, declare it below, add it to the table in ktest.c. */
#ifndef NUCLEUS_KTEST_H
#define NUCLEUS_KTEST_H
#include <stdint.h>

#define KT_CHECK(cond) do { if (!(cond)) { ktest_fail(__FILE__, __LINE__, #cond); return 1; } } while (0)

void ktest_fail(const char *file, int line, const char *what);
/* Runs the tests named in text[0..len). Never returns. */
void ktest_run(const char *text, uint64_t len) __attribute__((noreturn));

/* ktest_trap.c */
int kt_trap_ud_fixup(void);
int kt_trap_gp_fixup(void);
int kt_trap_pf_fixup(void);
int kt_trap_unhandled_ud(void);   /* deliberately panics: REG-0005 */

/* ktest_mm.c */
int kt_pmm_alloc_all_free_all(void);
int kt_vmm_map_write_unmap(void);
int kt_vmm_protect_readonly(void);
int kt_vmm_kernel_wx(void);
int kt_smap_smep_user_page(void);   /* ktest_protect.c, W20-S02 */
int kt_nx_kernel_data(void);
int kt_vm_reserve_commit(void);
int kt_vm_reserve_hint(void);

/* ktest_irq.c */
int kt_lapic_self_ipi(void);
int kt_time_tick_rate(void);
int kt_irq_wait_pit(void);
int kt_irq_pending_before_wait(void);
int kt_irq_masked_until_ack(void);
int kt_irq_syscall(void);
int kt_irq_ioapic_routes(void);   /* W27-S01 */
int kt_irq_msi_self(void);

/* ktest_sched.c */
int kt_sched_ping_pong(void);
int kt_sched_preempts(void);
int kt_sched_sleep_and_fs_base(void);
int kt_sched_stack_guard(void);
int kt_sse_state_per_thread(void);
int kt_avx_state_per_thread(void);   /* W20-S03 */
int kt_bug0023_join_twice(void);
int kt_bug0050_many_threads(void);
int kt_bug0050_many_spaces(void);
int kt_bug0156_thousands_of_threads(void);

/* ktest_sync.c */
int kt_spinlock_counter(void);
int kt_futex_ping_pong(void);
int kt_futex_timeout_and_eagain(void);
int kt_bug0053_kprint_guard_waits(void);

/* ktest_syscall.c */
int kt_syscall_getpid(void);
int kt_syscall_write(void);
int kt_shim_unknown_once(void);
int kt_shim_sigaction_kept(void);
int kt_madvise_dontneed_zeroes(void);
int kt_madvise_returns_frames(void);
int kt_bug0061_reserve_scales(void);
int kt_bug0059_wake_runs_at_next_tick(void);
int kt_bug0059_woken_never_starve(void);
int kt_bug0273_boost_is_one_slice(void);   /* ktest_boost.c */
int kt_bug0346_short_naps(void);           /* ktest_naps.c */
int kt_bug0347_kick(void);
int kt_bug0027_fault_in_present(void);
int kt_pat_wc_mapping(void);          /* W21-S04 */
int kt_screen_gop_text(void);         /* W26-S04 */
int kt_smp_pat_everywhere(void);
int kt_bug0064_spinlock_in_order(void);
int kt_nu_bootinfo_mmio(void);
int kt_nu_mem_info(void);
int kt_nu_set_realtime(void);

/* ktest_user.c */
int kt_uspace_map_translate(void);
int kt_uspace_protect_batch(void);
int kt_uspace_kernel_half_shared(void);
int kt_uspace_barrier(void);
int kt_bug0243_page_below_limit(void);
int kt_uthread_cpu(void);

/* ktest_uthread.c */
int kt_uthread_syscalls(void);
int kt_uthread_faults(void);
int kt_uthread_preempt_kill(void);
int kt_uthread_noncanonical_return(void);
int kt_uthread_fs_base(void);

/* ktest_uregs.c */
int kt_uthread_regs(void);
int kt_uthread_fault_resumes(void);
int kt_uthread_interrupt(void);
int kt_uthread_fork_exec(void);
int kt_bug0060_regs_of_a_killed_thread(void);
int kt_bug0245_user_gs_base(void);
/* ktest_quickfill.c (W55-S02) */
int kt_quickfill_walks(void);
int kt_quickfill_sparse(void);
int kt_quickfill_asks_go(void);
int kt_quickfill_beside_unmap(void);
int kt_quickfutex(void);   /* ktest_quickfutex.c, W55-S03 */
int kt_bug0153_second_kill_waits_for_the_count(void);
int kt_uthread_xstate(void);   /* W35-S02: ktest_xstate.c */
int kt_uthread_int3(void);
int kt_uthread_start_held(void);
int kt_uthread_debugregs(void);   /* W35-S06: ktest_debugregs.c */

/* ktest_smp.c (W20-S05): suite "smp" runs on -smp 4 */
int kt_uthread_gs_reload(void);
int kt_cputime(void);
int kt_smp_cpus_online(void);
int kt_smp_percpu(void);
int kt_smp_spin_counter(void);
int kt_smp_broken_trampoline(void);   /* must fail: run_all.sh REG-0008 */
/* ktest_smp_sched.c (W20-S06) */
int kt_smp_threads_everywhere(void);
int kt_smp_futex_ping_pong(void);
int kt_smp_migration(void);
/* ktest_tlb.c (W20-S07) */
int kt_smp_shootdown_protect(void);
int kt_smp_shootdown_unmap(void);
int kt_bug0067_pinned_thread_stays(void);
int kt_bug0203_wake_while_busy(void);
int kt_smp_user_threads_everywhere(void);
/* ktest_smt.c (BUG-0127), suite "smt" on -smp 4,cores=2,threads=2 */
int kt_smt_topology(void);
/* ktest_cgsched.c (W39-S05), suite "cgsched" */
int kt_cgsched_weights(void);
int kt_cgsched_quota(void);
int kt_cgsched_calls(void);
int kt_smt_busy_threads_spread(void);
/* 1 if the ktest boot module names this test (smp.c breaks the trampoline for one). */
int ktest_listed(const char *name);
#endif
