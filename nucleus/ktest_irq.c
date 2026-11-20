/* ktest_irq.c - interrupts with IF=1: the LAPIC delivers, the IRQ path
 * (IST1, copy to the kernel stack, dispatch, EOI, iretq) returns cleanly;
 * ISA lines wake the thread waiting in irq_wait (W7-S01). */
#include "ktest.h"
#include "apic.h"
#include "trap.h"
#include "cpu.h"
#include "time.h"
#include "kprintf.h"
#include "irq.h"
#include "io.h"
#include "sched.h"
#include "errno.h"
#include "acpi.h"
#include "ioapic.h"
#include "irqroute.h"
#include "percpu.h"

#define VEC_TEST 0x40

static volatile uint64_t g_hits;
static volatile uint64_t g_seen_rsp;

static void on_test_irq(struct trap_frame *f) {
    g_hits++;
    g_seen_rsp = f->rsp;
    lapic_eoi();
}

int kt_lapic_self_ipi(void) {
    trap_set_handler(VEC_TEST, on_test_irq);
    g_hits = 0;
    uint64_t marker = 0x5eed;                     /* a callee-visible local that must survive */
    uint64_t flags = read_rflags();               /* leave IF as we found it */
    cpu_sti();
    for (uint64_t i = 1; i <= 100; i++) {         /* one at a time: IPIs to one vector coalesce */
        lapic_self_ipi(VEC_TEST);
        for (volatile int spin = 0; spin < 1000000 && g_hits < i; spin++) { }
    }
    if (!(flags & RFLAGS_IF)) cpu_cli();
    KT_CHECK(g_hits == 100);
    KT_CHECK(marker == 0x5eed);
    KT_CHECK(g_seen_rsp != 0);
    return 0;
}

/* Ticks of the LAPIC timer in a 100 ms TSC busy-wait; 0 if time went back. */
static uint64_t ticks_in_100ms(void) {
    uint64_t last = time_monotonic_ns();
    uint64_t t0 = last, k0 = time_ticks();
    while (last - t0 < 100ull * 1000 * 1000) {
        uint64_t now = time_monotonic_ns();
        if (now < last) return 0;
        last = now;
    }
    return time_ticks() - k0;
}

/* Two independent clocks must agree: a 100 ms TSC busy-wait sees 100 +- 5
 * LAPIC timer ticks, and monotonic time never goes backwards. A hypervisor
 * that stops running this CPU for a while drops the ticks it missed (KVM
 * under load: 86 once; BUG-0057), so a short count is measured up to three
 * times; a miscalibrated timer is wrong every time, and too many ticks fail
 * at once. */
int kt_time_tick_rate(void) {
    uint64_t flags = read_rflags();
    cpu_sti();
    uint64_t ticks = 0;
    for (int try = 0; try < 3; try++) {
        ticks = ticks_in_100ms();
        kprintf("[ktest] time: %llu ticks in 100 ms (tsc %llu Hz)\n",
                (unsigned long long)ticks, (unsigned long long)time_tsc_hz());
        if (ticks == 0 || ticks >= 95) break;
    }
    if (!(flags & RFLAGS_IF)) cpu_cli();
    KT_CHECK(ticks >= 95 && ticks <= 105);
    return 0;
}

/* ---- ISA lines through the 8259 (W7-S01): PIT channel 0 in mode 0 raises
 * IRQ 0 once, when its count runs out. The BIOS left it running at 18.2 Hz,
 * and edges seen while the line was masked are latched by the 8259, so each
 * test first stops the PIT and drains whatever was latched. */
#define PIT_CH0      0x40
#define PIT_CMD      0x43
#define PIT_TICKS_MS 1193u
#define MS           1000000ull

static void pit_oneshot(uint16_t count) {
    outb(PIT_CMD, 0x30);                     /* channel 0, lo/hi byte, mode 0 */
    outb(PIT_CH0, (uint8_t)count);
    outb(PIT_CH0, (uint8_t)(count >> 8));
}

/* Afterwards: line 0 armed and unmasked, nothing pending, the PIT silent. */
static void irq0_quiesce(void) {
    pit_oneshot(0xFFFF);                     /* ~55 ms, then no more edges */
    irq_wait(0);                             /* a latched edge or that one */
    thread_sleep_ns(60 * MS);                /* the 55 ms edge is latched by now */
    irq_ack(0);
    thread_sleep_ns(1 * MS);
    if (irq_pending(0)) { irq_wait(0); irq_ack(0); }
}

int kt_irq_wait_pit(void) {
    irq0_quiesce();
    uint64_t n0 = irq_count(0), t0 = time_monotonic_ns();
    pit_oneshot(10 * PIT_TICKS_MS);
    KT_CHECK(irq_wait(0) == 0);
    uint64_t dt = time_monotonic_ns() - t0;
    irq_ack(0);
    kprintf("[ktest] irq: pit one-shot of 10 ms woke the waiter after %llu us\n",
            (unsigned long long)(dt / 1000));
    KT_CHECK(dt >= 9 * MS && dt <= 30 * MS);
    KT_CHECK(irq_count(0) == n0 + 1);
    return 0;
}

/* PIT-29: an interrupt with no waiter is kept, the next wait returns at once. */
int kt_irq_pending_before_wait(void) {
    irq0_quiesce();
    pit_oneshot(PIT_TICKS_MS);
    thread_sleep_ns(5 * MS);
    KT_CHECK(irq_pending(0));
    uint64_t t0 = time_monotonic_ns();
    KT_CHECK(irq_wait(0) == 0);
    KT_CHECK(time_monotonic_ns() - t0 < 1 * MS);
    KT_CHECK(!irq_pending(0));
    irq_ack(0);
    return 0;
}

/* On the 8259 the ISR masks the line and only irq_ack lets the next
 * interrupt in. On the I/O APIC an edge line is never masked once armed
 * (a masked pin drops edges, W27-S01): the next edge is counted at once. */
int kt_irq_masked_until_ack(void) {
    irq0_quiesce();
    pit_oneshot(PIT_TICKS_MS);
    KT_CHECK(irq_wait(0) == 0);              /* 8259: masked now, not acked */
    uint64_t n = irq_count(0);
    pit_oneshot(PIT_TICKS_MS);
    thread_sleep_ns(5 * MS);
    if (irq_uses_ioapic()) {
        KT_CHECK(irq_count(0) == n + 1 && irq_pending(0));
        KT_CHECK(irq_wait(0) == 0);
        irq_ack(0);
        return 0;
    }
    KT_CHECK(irq_count(0) == n && !irq_pending(0));
    irq_ack(0);                              /* the 8259 latched the edge: delivered now */
    thread_sleep_ns(1 * MS);
    KT_CHECK(irq_count(0) == n + 1 && irq_pending(0));
    KT_CHECK(irq_wait(0) == 0);
    irq_ack(0);
    return 0;
}

/* BUG-0054: an 8259 may raise a spurious IRQ 7 or 15 (KVM's does, as real
 * ones do; TCG's never did): it is counted and dropped (PIT-28), so neither
 * line, which no device uses in these suites, ever sees a wake-up. */
static int spurious_were_dropped(void) {
    return irq_count(7) == 0 && !irq_pending(7) && irq_count(15) == 0 && !irq_pending(15);
}

static long sys1(long nr, long a0) {
    long ret;
    __asm__ volatile("syscall" : "=a"(ret) : "a"(nr), "D"(a0) : "rcx", "r11", "memory");
    return ret;
}

/* The Go kernel's path: nu_irq_wait / nu_irq_ack through the SYSCALL gate. */
int kt_irq_syscall(void) {
    irq0_quiesce();
    pit_oneshot(2 * PIT_TICKS_MS);
    KT_CHECK(sys1(0x1000, 0) == 0);
    KT_CHECK(sys1(0x1001, 0) == 0);
    KT_CHECK(sys1(0x1000, 2) == -EINVAL);    /* the cascade */
    KT_CHECK(sys1(0x1000, 16) == -EINVAL);
    KT_CHECK(sys1(0x1001, 1ll << 32) == -EINVAL);
    KT_CHECK(spurious_were_dropped());
    return 0;
}

/* W27-S01: with an I/O APIC in the MADT, the ISA lines go through it: the
 * PIT's line 0 is GSI 2 on QEMU (an override), the keyboard's line 1 is
 * edge and active high, every pin starts masked until a driver arms it,
 * and the 8259 hears nothing. */
int kt_irq_ioapic_routes(void) {
    if (!irq_uses_ioapic()) {                     /* no I/O APIC in the MADT, or kargs irq=pic */
        kprintf("[ktest] irq: 8259 via lint0 (madt i/o apic at %llx)\n",
                (unsigned long long)(acpi_machine() ? acpi_machine()->ioapic_pa : 0));
        KT_CHECK((irq_route(0) & 0xFF) == IRQ_KIND_PIC && (irq_route(0) >> IRQ_ROUTE_SHIFT) == 0);
        KT_CHECK((irq_route(11) & 0xFF) == IRQ_KIND_PIC);
        return 0;
    }
    KT_CHECK(acpi_machine() && acpi_machine()->ioapic_pa);
    long r0 = irq_route(0), r1 = irq_route(1);
    KT_CHECK((r0 & 0xFF) == IRQ_KIND_IOAPIC && (r0 >> IRQ_ROUTE_SHIFT) == 2);
    KT_CHECK((r1 & 0xFF) == IRQ_KIND_IOAPIC && (r1 >> IRQ_ROUTE_SHIFT) == 1);
    KT_CHECK(!(r1 & (IRQ_ROUTE_LEVEL | IRQ_ROUTE_ACTIVE_LOW)));
    KT_CHECK(irq_route(2) == -EINVAL && irq_route(16) == -EINVAL);
    KT_CHECK(ioapic_read_entry(1) & IOREDTBL_MASKED);        /* nobody armed the keyboard */
    KT_CHECK((ioapic_read_entry(2) & 0xFF) == VEC_IRQ_BASE); /* irq0_quiesce armed the PIT */
    KT_CHECK(!(ioapic_read_entry(2) & IOREDTBL_MASKED));
    kprintf("[ktest] irq: line 0 on gsi 2, line 1 on gsi 1, both edge\n");
    return 0;
}

/* An MSI line: its message names this CPU and its vector; a self-IPI on
 * that vector stands in for the device's write and wakes the waiter. */
int kt_irq_msi_self(void) {
    uint64_t addr;
    uint32_t data;
    long line = irq_alloc_msi(&addr, &data);
    KT_CHECK(line >= (long)IRQ_MSI_FIRST && line < (long)(IRQ_MSI_FIRST + IRQ_MSI_LINES));
    /* CPU 0's APIC, where irq_init sends every line: not this thread's
     * CPU, which on -smp 4 may be any (W27-S01's suite saw it move). */
    KT_CHECK(addr == (0xFEE00000ull | ((uint64_t)g_cpus[0].apic_id << 12)));
    KT_CHECK(data == (uint32_t)(VEC_MSI_BASE + line - IRQ_MSI_FIRST));
    KT_CHECK((irq_route((uint64_t)line) & 0xFF) == IRQ_KIND_MSI);
    uint64_t flags = read_rflags();
    cpu_sti();
    lapic_self_ipi((uint8_t)data);
    KT_CHECK(irq_wait((uint64_t)line) == 0);
    KT_CHECK(irq_count((uint64_t)line) == 1 && !irq_pending((uint64_t)line));
    lapic_self_ipi((uint8_t)data);                      /* no waiter: kept pending */
    thread_sleep_ns(1 * MS);
    KT_CHECK(irq_pending((uint64_t)line));
    KT_CHECK(irq_wait((uint64_t)line) == 0 && irq_ack((uint64_t)line) == 0);
    if (!(flags & RFLAGS_IF)) cpu_cli();
    KT_CHECK(spurious_were_dropped());
    return 0;
}
