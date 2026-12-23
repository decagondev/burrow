/* quickfutex.c - the futex calls that wait for nothing, answered without
 * the Go kernel (W55-S03, BUG-0276): a private wake where nobody waits, and
 * a private wait whose word has already changed. In ripgrep's build they are
 * 98 of 100 futex calls. Every queue stays Go's (kernel/proc/futex.go); it
 * counts its waiters by address in the share, before it reads the word.
 *
 * The order that makes a wake safe to answer: a waiter is counted, then its
 * word is read; a waker changes the word, then the count is read here. So
 * either the waiter sees the new word, or the waker sees the waiter.
 *
 * Must never: answer a call Go would refuse (it is left to Go, which says
 * why), or one a tracer, a filter or audit may want: Go sets futex_on only
 * while none does. Docs: docs/03-decisions/ADR-0020-quick-answers.md. */
#include "quickfill.h"
#include "uspace.h"
#include "protect.h"
#include "trap.h"
#include "cpu.h"
#include "errno.h"

/* Linux's futex operations, with FUTEX_PRIVATE_FLAG. */
#define OP_WAIT            (0u | 128u)
#define OP_WAKE            (1u | 128u)
#define OP_WAIT_BITSET     (9u | 128u)
#define OP_WAKE_BITSET     (10u | 128u)
#define OP_CLOCK_REALTIME  256u

#define NS_PER_S           1000000000ull

/* An aligned word of the calling process's memory; 0 if it is not there. */
static int read_user(uint64_t va, uint64_t *out) {
    if (va >= USER_VA_TOP) return 0;
    uint64_t flags = irq_save();
    if (protect_smap()) stac();
    int rc = probe_read64(va, out);
    if (protect_smap()) clac();
    irq_restore(flags);
    return rc == 0;
}

/* A timeout Go would accept (its value does not matter: nothing waits). */
static int timeout_ok(uint64_t va) {
    uint64_t sec, nsec;
    if (!va) return 1;
    return !(va & 7) && read_user(va, &sec) && read_user(va + 8, &nsec) && !(sec >> 63) && nsec < NS_PER_S;
}

static int word_changed(uint64_t va, uint32_t val) {
    uint64_t pair;
    if (!read_user(va & ~7ull, &pair)) return 0;
    return (uint32_t)(va & 4 ? pair >> 32 : pair) != val;
}

int quickfutex(struct quickfill *q, const struct futex_args *a, long *result) {
    struct qf_share *s = __atomic_load_n(&q->share, __ATOMIC_ACQUIRE);
    if (!s || !__atomic_load_n(&s->futex_on, __ATOMIC_ACQUIRE) || (a->va & 3) || a->va >= USER_VA_TOP) return 0;
    uint64_t op = a->op;
    if ((op == OP_WAIT_BITSET || op == OP_WAKE_BITSET || op == (OP_WAIT_BITSET | OP_CLOCK_REALTIME)) && !(uint32_t)a->bitset)
        return 0;
    switch (op) {
    case OP_WAKE:
    case OP_WAKE_BITSET:
        __atomic_thread_fence(__ATOMIC_SEQ_CST);    /* the program's write to the word, then the count */
        if (__atomic_load_n(&s->waiters[QF_WAITER_SLOT(a->va)], __ATOMIC_SEQ_CST)) return 0;
        *result = 0;
        return 1;
    case OP_WAIT:
    case OP_WAIT_BITSET:
    case OP_WAIT_BITSET | OP_CLOCK_REALTIME:
        if (!timeout_ok(a->timeout) || !word_changed(a->va, a->val)) return 0;
        *result = -EAGAIN;
        return 1;
    default:
        return 0;
    }
}
