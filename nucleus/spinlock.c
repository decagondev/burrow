/* spinlock.c - the deadlock report, and kprintf's cross-CPU guard. The guard
 * never waits for ever: after KPRINT_WAIT_CYCLES of the TSC it prints
 * anyway, so a CPU that panics inside a line (or while another CPU is stuck
 * holding it) is heard. The bound is time, not spins (BUG-0053): under
 * nested KVM a serial character is a slow exit, and a line outlasted four
 * million spins, so lines came out interleaved a character at a time.
 * spinlock.h; ADR-0011. */
#include "spinlock.h"
#include "panic.h"

static volatile uint32_t g_kprint_locked;

void spin_deadlock(const struct spinlock *l) {
    panic("spinlock '%s' never released (deadlock or re-entry)", l->name ? l->name : "?");
}

uint64_t kprint_enter(void) {
    uint64_t f = irq_save();
    uint64_t start_tsc = rdtsc();
    while (rdtsc() - start_tsc < KPRINT_WAIT_CYCLES) {
        if (!__atomic_exchange_n(&g_kprint_locked, 1, __ATOMIC_ACQUIRE)) return f;
        tlb_poll();                     /* contended: other CPUs run, so GS is bound */
        __asm__ volatile("pause");
    }
    return f;                           /* stuck holder: print over it */
}

void kprint_leave(uint64_t flags) {
    __atomic_store_n(&g_kprint_locked, 0, __ATOMIC_RELEASE);
    irq_restore(flags);
}
