/* quickfill.c - a first touch of anonymous memory answered on the CPU it
 * happened on, with no request to the Go kernel (W55-S02, BUG-0276).
 *
 * Go says in a shared page which ranges it would fill with zeros, and reads
 * there afterwards which pages were filled. The page's owner word is the
 * lock: Go takes it with the process's memory lock and keeps it as long, so
 * while Go looks at or changes a process's memory nothing is filled here.
 * What Go has not allowed, or while it is Go's turn, is a request as ever.
 *
 * Must never: wait for Go (it may be descheduled on this very CPU), refuse
 * an access (only Go sends a signal), or decide what a process may have:
 * limits and accounting are Go's, which shares no range where one applies.
 * Docs: docs/03-decisions/ADR-0020-quick-answers.md. */
#include "quickfill.h"
#include "uspace.h"
#include "vmm.h"
#include "frames.h"
#include "cpu.h"
#include "tlb.h"

#define PAGE           4096ull
#define WINDOW_PAGES   16u              /* as anonaround.go's anonAroundPages */
#define PF_PRESENT     (1u << 0)
#define PF_WRITE       (1u << 1)
#define PF_FETCH       (1u << 4)

static int present(struct addr_space *as, uint64_t va) {
    uint64_t pa, flags;
    return vm_translate(as, va, &pa, &flags) == PT_OK;
}

static const struct qf_range *range_of(const struct qf_share *s, uint64_t va) {
    for (uint32_t i = 0; i < QF_RANGES; i++)
        if (va >= s->range[i].start && va < s->range[i].end) return &s->range[i];
    return 0;
}

/* The pages to fill for a touch of p, by W36-S02's rule: p alone, or up to
 * WINDOW_PAGES away from a neighbour that is there already. */
static void window(struct addr_space *as, const struct qf_range *r, uint64_t p, uint64_t *lo, uint64_t *hi) {
    *lo = p;
    *hi = p + PAGE;
    if (p > r->start && present(as, p - PAGE)) {
        while (*hi < r->end && *hi < p + WINDOW_PAGES * PAGE && !present(as, *hi)) *hi += PAGE;
    } else if (*hi < r->end && present(as, *hi)) {
        while (*lo > r->start && *lo + WINDOW_PAGES * PAGE > *hi && !present(as, *lo - PAGE)) *lo -= PAGE;
    }
}

/* The share is ours. */
static int fill(struct addr_space *as, struct quickfill *q, uint64_t p, int write) {
    struct qf_share *s = q->share;
    const struct qf_range *r = range_of(s, p);
    if (!r || (write && !(r->prot & UPROT_WRITE))) return 0;
    if (present(as, p)) return 1;       /* another thread's fault filled it */
    uint64_t lo, hi;
    window(as, r, p, &lo, &hi);
    if (s->log_count + (hi - lo) / PAGE > QF_LOG_ENTRIES) return 0;
    if (frames_free_count() <= user_reserve_frames(frames_total_count()) + WINDOW_PAGES) return 0;
    int done = 0;
    for (uint64_t va = lo; va < hi; va += PAGE) {
        uint64_t pa = frame_alloc_zeroed();
        if (!pa) break;
        if (vm_map(as, va, pa, PAGE, uspace_pte_flags(r->prot)) != PT_OK) {
            frame_free(pa);
            break;
        }
        q->log[s->log_count++] = (struct qf_log_entry){ va, pa | r->prot };
        if (va == p) done = 1;
    }
    return done;
}

/* 1 once the share is ours, 0 if it is Go's. Another CPU's fault in the
 * same space holds it for microseconds, with interrupts off. */
static int take(struct qf_share *s) {
    for (;;) {
        uint32_t was = QF_FREE;
        if (__atomic_compare_exchange_n(&s->owner, &was, QF_NUCLEUS, 0, __ATOMIC_ACQUIRE, __ATOMIC_RELAXED))
            return 1;
        if (was == QF_GO) return 0;
        tlb_poll();                     /* the holder may wait for this CPU's TLB */
        cpu_pause();
    }
}

int quickfill_fault(struct addr_space *as, struct quickfill *q, uint64_t va, uint64_t error) {
    struct qf_share *s = __atomic_load_n(&q->share, __ATOMIC_ACQUIRE);
    if (!s || (error & (PF_PRESENT | PF_FETCH))) return 0;
    uint64_t flags = irq_save();        /* a thread switched out here would hold up the space */
    int done = 0;
    if (take(s)) {
        done = fill(as, q, va & ~(PAGE - 1), (error & PF_WRITE) != 0);
        __atomic_store_n(&s->owner, QF_FREE, __ATOMIC_RELEASE);
    }
    irq_restore(flags);
    return done;
}
