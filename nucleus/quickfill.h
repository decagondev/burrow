/* quickfill.h - first touches of anonymous memory (W55-S02, quickfill.c) and
 * futex calls that wait for nothing (S03, quickfutex.c) answered without Go. Two frames per address space are shared
 * with Go; the layout is mirrored by hand in kernel/proc/quickshare.go and
 * kernel/proc/proctest/quick.go, and described in NUCLEUS_ABI.md. */
#ifndef NUCLEUS_QUICKFILL_H
#define NUCLEUS_QUICKFILL_H
#include <stdint.h>

/* Whose turn the share is: nobody's, Go's (with the process's memory lock
 * held), or the nucleus's (for one fault). */
#define QF_FREE        0u
#define QF_GO          1u
#define QF_NUCLEUS     2u

#define QF_RANGES      128u
#define QF_LOG_ENTRIES 256u
#define QF_WAITERS     128u
#define QF_WAITER_SLOT(va) ((((va) >> 2) ^ ((va) >> 9)) % QF_WAITERS)

struct qf_range { uint64_t start, end, prot; };   /* start == end: unused */

struct qf_share {
    uint32_t owner;                     /* QF_* ; everything below is the owner's */
    uint32_t log_count;                 /* entries of the log Go has not read */
    struct qf_range range[QF_RANGES];   /* memory Go lets the nucleus fill with zeros */
    /* W55-S03 (quickfutex.c), not the owner's: Go changes them at any time */
    uint32_t futex_on, pad;             /* the nucleus may answer futex calls that wait for nothing */
    uint32_t waiters[QF_WAITERS];       /* threads in Go's queues, by QF_WAITER_SLOT of the word */
};

struct qf_log_entry { uint64_t va, pa_prot; };    /* the frame, and UPROT_* in the low bits */

_Static_assert(__builtin_offsetof(struct qf_share, range) == 8, "mirrored in quickshare.go");
_Static_assert(__builtin_offsetof(struct qf_share, futex_on) == 3080, "mirrored in quickshare.go");
_Static_assert(sizeof(struct qf_range) == 24 && sizeof(struct qf_share) <= 4096, "one frame");
_Static_assert(QF_LOG_ENTRIES * sizeof(struct qf_log_entry) == 4096, "one frame");

struct quickfill {
    struct qf_share *share;             /* 0: Go has set none, every fault is its */
    struct qf_log_entry *log;
};

struct addr_space;

/* A ring-3 page fault at va (< USER_VA_TOP) with this error code: 1 when
 * the page is there now and the thread may go on, 0 when Go must decide. */
int quickfill_fault(struct addr_space *as, struct quickfill *q, uint64_t va, uint64_t error);

/* futex(va, op, val, timeout, -, bitset) from ring 3, on the caller's CR3: 1
 * with *result when it waits for nothing, 0 when Go must decide. */
struct futex_args { uint64_t va, op; uint32_t val; uint64_t timeout, bitset; };
int quickfutex(struct quickfill *q, const struct futex_args *a, long *result);
#endif
