/* thread.c - creating, joining and finding threads, and each CPU's first
 * thread (sched.h). Slots change state only under g_sched_lock. A slot's
 * kernel stack is unmapped and freed at join; the unmap is shot down on every
 * CPU (tlb.c, W20-S07) before its frames are reused. Never switches threads
 * itself (sched.c does). ADR-0011. */
#include "sched_priv.h"
#include "trap.h"
#include "fpu.h"
#include "percpu.h"
#include "gdt.h"
#include "time.h"
#include "vmm.h"
#include "frames.h"
#include "cpu.h"
#include "kprintf.h"
#include "lib_string.h"
#include "panic.h"
#include "cputime.h"
#include "smp.h"

_Static_assert(KSTACK_REGION + THREADS_MAX * KSTACK_SLOT <= AP_STACK_REGION,
               "the threads' kernel stacks must end below the AP stacks (BUG-0050)");
_Static_assert(AP_STACK_REGION + 0x1000000ull <= THREAD_TABLE_VA,
               "the thread table lies above the AP stacks (BUG-0156)");

#define MSR_FS_BASE 0xC0000100u

extern void thread_start(void), thread_start_frame(void), thread_start_held(void);          /* switch.asm */
extern char boot_stack[], boot_stack_top[];                         /* entry.asm */

void thread_bootstrap(void (*fn)(void *), void *arg);   /* from switch.asm */
void thread_bootstrap(void (*fn)(void *), void *arg) {
    sched_start_tail();                 /* first run: from schedule_locked, lock held, IF=0 */
    cpu_sti();
    fn(arg);
    thread_exit();
}

static void idle_main(void *arg) { (void)arg; sched_idle(); }

/* Lock held. The first free slot, from the taken-slot bitmap (BUG-0156). */
static struct thread *alloc_slot(void) {
    int32_t i = slotbits_first_clear(g_slot_busy, SLOT_WORDS);
    return i < 0 ? 0 : &g_threads[i];
}

/* Lock held. A new id for slot t: its slot in the low THREAD_SLOT_BITS, a
 * generation above that one more than the slot's last, kept below 2^31 (Go's
 * clone takes it as a Linux tid), so thread_find needs no search (BUG-0156). */
static uint32_t new_id(const struct thread *t) {
    uint32_t gen = ((t->id >> THREAD_SLOT_BITS) + 1) & ((1u << (31 - THREAD_SLOT_BITS)) - 1);
    return ((gen ? gen : 1) << THREAD_SLOT_BITS) | thread_slot(t);
}

/* Maps the thread table at THREAD_TABLE_VA from zeroed frames, once, before
 * sched_init's first slot (BUG-0156: 4096 slots are about 5.5 MiB). */
static void thread_table_map(void) {
    uint64_t bytes = (uint64_t)THREADS_MAX * sizeof(struct thread);
    for (uint64_t off = 0; off < bytes; off += PAGE_4K) {
        uint64_t pa = frame_alloc_zeroed();
        if (!pa || vm_map(vmm_kernel(), THREAD_TABLE_VA + off, pa, PAGE_4K, PTE_W | PTE_NX) != PT_OK)
            panic("cannot map the thread table at %p", (void *)(uintptr_t)(THREAD_TABLE_VA + off));
    }
}

/* Maps the slot's zeroed kernel stack once; later threads in the slot reuse it. 0 ok. */
static int map_kstack(struct thread *t) {
    uint64_t base = KSTACK_REGION + (uint64_t)(t - g_threads) * KSTACK_SLOT + PAGE_4K;   /* guard below */
    if (t->kstack_bottom == base) return 0;
    for (uint64_t off = 0; off < KSTACK_BYTES; off += PAGE_4K) {
        uint64_t pa = frame_alloc_zeroed();
        if (!pa || vm_map(vmm_kernel(), base + off, pa, PAGE_4K, PTE_W | PTE_NX) != PT_OK) {
            if (pa) frame_free(pa);
            if (off) vm_unmap(vmm_kernel(), base, off, 1);   /* never ran: no CPU caches it */
            return -1;
        }
    }
    t->kstack_bottom = base;
    t->kstack_top = base + KSTACK_BYTES;
    return 0;
}

static void reset_fields(struct thread *t, const char *name, int pin) {
    t->fs_base = 0;
    t->gs_base = 0;
    t->cr3 = vmm_kernel()->pt.root;
    t->uspace = 0;
    t->killed = 0;
    t->req_state = 0;
    t->req_next = 0;
    t->uframe = 0;
    t->interrupt = 0;
    t->timed_out = 0;
    t->wait_next = 0;
    t->woken = 0;
    t->boost_ticks = 0;
    t->starved = 0;
    t->name = name;
    t->pin_cpu = pin;
    t->cpu = 0;
    memset(t->dr, 0, sizeof t->dr);   /* W35-S06: a new thread, fork's child too, has no breakpoints */
    cputime_reset(t, 0);
    t->left_cpu = 0;                  /* BUG-0127 */
    fpu_init_area(t->fx);
}

/* A slot with a kernel stack, claimed but not runnable yet. */
static struct thread *thread_alloc(const char *name, int pin) {
    uint64_t f = spin_lock_irqsave(&g_sched_lock);
    struct thread *t = alloc_slot();
    if (t) {                            /* claim the slot; not runnable yet, and   */
        thread_set_wake(t, 0);          /* no stale timeout may let a tick wake it */
        thread_set_state(t, T_BLOCKED);
        t->is_idle = 0;
    }
    spin_unlock_irqrestore(&g_sched_lock, f);
    if (!t) return 0;
    if (map_kstack(t) != 0) {
        f = spin_lock_irqsave(&g_sched_lock);
        thread_set_state(t, T_FREE);
        spin_unlock_irqrestore(&g_sched_lock, f);
        return 0;
    }
    reset_fields(t, name, pin);
    return t;
}

/* sp: the stack switch_to will pop from (6 registers, then a return address). */
static struct thread *thread_publish(struct thread *t, uint64_t *sp) {
    t->rsp = (uint64_t)(uintptr_t)sp;
    uint64_t f = spin_lock_irqsave(&g_sched_lock);
    t->id = new_id(t);
    sched_new(t);                       /* runnable, at the least virtual run time (sched_pick.c) */
    sched_kick(t);
    spin_unlock_irqrestore(&g_sched_lock, f);
    return t;
}

static struct thread *create_kernel(const char *name, void (*fn)(void *), void *arg, int pin) {
    struct thread *t = thread_alloc(name, pin);
    if (!t) return 0;
    /* Initial stack, read by switch_to's pops and ret (see switch.asm):
     * [top-8] 0  [top-16] thread_start  then r15 r14 r13=arg r12=fn rbx rbp */
    uint64_t *sp = (uint64_t *)(uintptr_t)t->kstack_top;
    *--sp = 0;
    *--sp = (uint64_t)(uintptr_t)thread_start;
    *--sp = 0;                          /* rbp */
    *--sp = 0;                          /* rbx */
    *--sp = (uint64_t)(uintptr_t)fn;    /* r12 */
    *--sp = (uint64_t)(uintptr_t)arg;   /* r13 */
    *--sp = 0;                          /* r14 */
    *--sp = 0;                          /* r15 */
    return thread_publish(t, sp);
}

struct thread *thread_create(const char *name, void (*fn)(void *), void *arg) {
    return create_kernel(name, fn, arg, PIN_ANY);
}

/* BUG-0067: pinned before it is published, so it never runs elsewhere. */
struct thread *thread_create_on(const char *name, void (*fn)(void *), void *arg, uint32_t cpu) {
    return create_kernel(name, fn, arg, (int)cpu);
}

struct thread *thread_create_from_frame(const char *name, const struct trap_frame *frame,
                                        uint64_t fs_base) {
    return thread_create_user(name, frame, fs_base, 0, vmm_kernel()->pt.root, 0, 0, 0);
}

/* Go and user threads run on any CPU since TLB shootdown (W20-S07). */
struct thread *thread_create_user(const char *name, const struct trap_frame *frame,
                                  uint64_t fs_base, uint64_t gs_base, uint64_t cr3, uint64_t uspace,
                                  const uint8_t *fx, int held) {
    struct thread *t = thread_alloc(name, PIN_ANY);
    if (!t) return 0;
    if (fx) fpu_set_legacy(t->fx, fx);   /* a fork child keeps its parent's x87/SSE state */
    t->cr3 = cr3;                       /* before thread_publish: it may run at once */
    t->uspace = uspace;
    t->in_user = uspace != 0 && !held;  /* its first stint is spent in ring 3 (cputime.c) */
    t->interrupt = held;                /* W35-S03: it asks Go before its first instruction */
    /* [top - frame] the trap frame  [below] thread_start_frame  then 6 zero
     * registers: switch_to pops, "returns" into thread_start_frame, which
     * drops the scheduler's lock and goes to trap_resume with RSP at the frame. */
    struct trap_frame *tf = (struct trap_frame *)(uintptr_t)(t->kstack_top - sizeof *tf);
    *tf = *frame;
    uint64_t *sp = (uint64_t *)tf;
    *--sp = (uint64_t)(uintptr_t)(held ? thread_start_held : thread_start_frame);
    for (int i = 0; i < 6; i++) *--sp = 0;
    t->fs_base = fs_base;
    t->gs_base = gs_base;               /* before thread_publish too (BUG-0245) */
    return thread_publish(t, sp);
}

/* Lock held, IF=0: the code running on this CPU becomes thread t. */
static void adopt(struct thread *t, const char *name, uint64_t bottom, uint64_t top) {
    struct percpu *c = this_cpu();
    reset_fields(t, name, (int)c->index);
    thread_set_state(t, T_RUNNING);
    t->id = new_id(t);
    t->cpu = c->index;
    t->kstack_bottom = bottom;
    t->kstack_top = top;
    c->current = t;
    c->kstack_top = top;
    c->kstack_bottom = bottom;
    tss_set_rsp0(top);
}

void sched_init(void) {
    thread_table_map();                 /* BUG-0156: before the first slot */
    spin_lock(&g_sched_lock);           /* IF is still off at boot */
    adopt(&g_threads[0], "main", (uint64_t)(uintptr_t)boot_stack, (uint64_t)(uintptr_t)boot_stack_top);
    spin_unlock(&g_sched_lock);         /* main stays on CPU 0: the boot flow, ktest_run */
    struct thread *idle = thread_create("idle", idle_main, 0);
    if (!idle) panic("cannot create the idle thread");
    idle->pin_cpu = 0;
    idle->is_idle = 1;                  /* only ever chosen by pick_next's fallback */
    this_cpu()->idle = idle;
    time_set_tick_hook(sched_on_tick);
    sched_resched_init();               /* BUG-0203 */
    cpu_sti();
    kprintf("[nucleus] sched ok (threads: main, idle; %u ms slice; irqs on)\n", TIMESLICE_TICKS);
}

void sched_init_cpu(uint64_t kstack_bottom, uint64_t kstack_top) {
    spin_lock(&g_sched_lock);           /* an AP, IF=0 */
    struct thread *t = alloc_slot();
    if (!t) panic("no thread slot for cpu %u's idle thread", this_cpu()->index);
    adopt(t, "idle", kstack_bottom, kstack_top);
    t->is_idle = 1;
    this_cpu()->idle = t;
    spin_unlock(&g_sched_lock);
}

/* The unmap is shot down on every CPU before the frames go back. */
static void release_stack(struct thread *t) {
    vm_unmap(vmm_kernel(), t->kstack_bottom, KSTACK_BYTES, 1);
    t->kstack_bottom = t->kstack_top = 0;
}

/* Joins thread id in slot t: waits for it to end, frees its stack, frees
 * the slot. Only one joiner reaps (T_DEAD -> T_REAPING, under the lock);
 * any other, and one that comes after the slot was freed or reused, just
 * waits for the id to leave the slot (BUG-0023: two kills of one thread at
 * once used to wait for ever on a slot the other had already freed). */
void thread_join_id(struct thread *t, uint32_t id) { thread_join_id_then(t, id, 0, 0); }

/* The reaper calls before_free(arg) after the stack and before the slot is
 * free, so every other joiner returns only after it (BUG-0153). */
void thread_join_id_then(struct thread *t, uint32_t id, void (*before_free)(uint64_t), uint64_t arg) {
    for (;;) {
        uint64_t f = irq_save();
        spin_lock(&g_sched_lock);
        int gone = t->state == T_FREE || t->id != id;
        int mine = !gone && t->state == T_DEAD;   /* under the lock: its CPU has left its stack */
        if (mine) thread_set_state(t, T_REAPING);
        spin_unlock(&g_sched_lock);
        if (mine) {
            release_stack(t);
            if (before_free) before_free(arg);
            spin_lock(&g_sched_lock);
            thread_set_state(t, T_FREE);
            spin_unlock(&g_sched_lock);
        }
        irq_restore(f);
        if (gone || mine) return;
        thread_yield();
    }
}

void thread_join(struct thread *t) {
    uint64_t f = spin_lock_irqsave(&g_sched_lock);
    uint32_t id = t->id;
    spin_unlock_irqrestore(&g_sched_lock, f);
    thread_join_id(t, id);
}

/* The id's slot holds it, or it is gone (BUG-0156: no search). */
struct thread *thread_find(uint32_t id) {
    struct thread *t = &g_threads[id & (THREADS_MAX - 1)];
    uint64_t f = spin_lock_irqsave(&g_sched_lock);
    struct thread *found = t->state != T_FREE && t->id == id ? t : 0;
    spin_unlock_irqrestore(&g_sched_lock, f);
    return found;
}

void thread_set_fs_base(struct thread *t, uint64_t fs) {
    uint64_t f = irq_save();
    t->fs_base = fs;
    if (t == this_cpu()->current) wrmsr(MSR_FS_BASE, fs);
    irq_restore(f);
}

/* In ring 0 the user's GS base is the one swapgs parked in KERNEL_GS_BASE
 * (ADR-0011), so that is the register a running thread's change goes to. */
void thread_set_gs_base(struct thread *t, uint64_t gs) {
    uint64_t f = irq_save();
    t->gs_base = gs;
    if (t == this_cpu()->current) wrmsr(MSR_KERNEL_GS_BASE, gs);
    irq_restore(f);
}
