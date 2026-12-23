/* ktest_quickfill.c - first touches the nucleus fills by itself (W55-S02,
 * quickfill.c). The ktest plays Go: it shares two frames with a tiny
 * process's space, says what may be filled, and keeps the books. */
#include "ktest.h"
#include "ktest_nu.h"
#include "quickfill.h"
#include "uspace.h"
#include "uthread.h"
#include "sched.h"
#include "frames.h"
#include "boot.h"
#include "cpu.h"
#include "errno.h"
#include "lib_string.h"

#define PAGE     4096ull
#define BASE     0x10000000ull
#define GETPID   39u

/* Writes 1 to the first byte of n pages from BASE, step bytes apart, then
 * getpid; for ever. A plain store: QEMU's TCG faults on the read half of an
 * add first, which read-only memory allows. n at 11, the step at 21, the operation at 15. */
static const uint8_t g_touch[] = {
    0x48, 0xBF, 0, 0, 0, 0x10, 0, 0, 0, 0,        /* mov rdi, BASE     */
    0xB9, 0, 0, 0, 0,                             /* mov ecx, n        */
    0xC6, 0x07, 0x01,                             /* mov byte [rdi], 1 */
    0x48, 0x81, 0xC7, 0, 0, 0, 0,                 /* add rdi, step     */
    0xFF, 0xC9,                                   /* dec ecx           */
    0x75, 0xF2,                                   /* jnz the store     */
    0xB8, GETPID, 0, 0, 0, 0x0F, 0x05,            /* getpid            */
    0xEB, 0xDA,                                   /* jmp the start     */
};
#define AT_COUNT 11
#define AT_OP    15
#define AT_STEP  21

struct qproc {
    struct uproc p;
    long share_pa, log_pa;
    struct qf_share *s;
    struct qf_log_entry *log;
};

static int qproc_new(struct qproc *q, uint32_t pages, int32_t step, int read_only) {
    uint8_t code[sizeof g_touch];
    memcpy(code, g_touch, sizeof code);
    memcpy(code + AT_COUNT, &pages, 4);
    memcpy(code + AT_STEP, &step, 4);
    if (read_only) { code[AT_OP] = 0x8A; code[AT_OP + 1] = 0x07; code[AT_OP + 2] = 0x90; }   /* mov al, [rdi] ; nop */
    KT_CHECK(uproc_new(&q->p, code, sizeof code, CODE_VA) == 0);
    q->share_pa = nu(0x1014, 1, 0, 0, 0, 0);
    q->log_pa = nu(0x1014, 1, 0, 0, 0, 0);
    KT_CHECK(q->share_pa > 0 && q->log_pa > 0);
    q->s = phys_to_virt((uint64_t)q->share_pa);
    q->log = phys_to_virt((uint64_t)q->log_pa);
    KT_CHECK(nu(0x103A, q->p.as, q->share_pa + 8, q->log_pa, 0, 0) == -EINVAL);
    KT_CHECK(nu(0x103A, q->p.as, q->share_pa, q->log_pa, 0, 0) == 0);
    KT_CHECK(nu(0x103A, q->p.as, q->share_pa, q->log_pa, 0, 0) == -EEXIST);
    return 0;
}

static void share_take(struct qf_share *s) {
    uint32_t was = QF_FREE;
    while (!__atomic_compare_exchange_n(&s->owner, &was, QF_GO, 0, __ATOMIC_ACQUIRE, __ATOMIC_RELAXED)) {
        was = QF_FREE;
        cpu_pause();
    }
}

static void share_drop(struct qf_share *s) { __atomic_store_n(&s->owner, QF_FREE, __ATOMIC_RELEASE); }

static void allow(struct qf_share *s, uint32_t slot, uint64_t pages, uint64_t prot) {
    s->range[slot] = (struct qf_range){ BASE, BASE + pages * PAGE, prot };
}

/* Kills the threads, takes the logged pages away and frees everything. */
static int qproc_free(struct qproc *q, const long *tid, int threads) {
    for (int i = 0; i < threads; i++) KT_CHECK(nu(0x1023, tid[i], 0, 0, 0, 0) == 0);
    share_take(q->s);
    for (uint32_t i = 0; i < q->s->log_count; i++) {
        KT_CHECK(nu(0x1012, q->p.as, (long)q->log[i].va, 4096, 0, 0) == 0);
        nu(0x1015, (long)(q->log[i].pa_prot & ~0xFFFull), 1, 0, 0, 0);
    }
    KT_CHECK(uproc_free(&q->p) == 0);
    nu(0x1015, q->share_pa, 1, 0, 0, 0);
    nu(0x1015, q->log_pa, 1, 0, 0, 0);
    return 0;
}

/* 40 pages walked up or down: no fault reaches the dispatcher, every page is
 * in the log once with the frame it is mapped to, and the last window stops
 * at the range's end. */
static int walk(int32_t step) {
    uint64_t free0 = frames_free_count();
    struct qproc q;
    KT_CHECK(qproc_new(&q, 40, step, 0) == 0);
    uint64_t low = step > 0 ? BASE : BASE - 39 * PAGE;
    q.s->range[77] = (struct qf_range){ low, low + 40 * PAGE, UPROT_WRITE };
    long tid = nu(0x1020, q.p.as, CODE_VA, STACK_TOP, 0, 0);
    KT_CHECK(tid > 0);
    KT_CHECK(next_req() == 1 && g_req[1] == GETPID);
    KT_CHECK(q.s->owner == QF_FREE && q.s->log_count == 40);
    uint64_t seen = 0;
    for (uint32_t i = 0; i < 40; i++) {
        uint64_t at = (q.log[i].va - low) / PAGE, pa = q.log[i].pa_prot & ~0xFFFull;
        KT_CHECK(at < 40 && !(seen >> at & 1));
        seen |= 1ull << at;
        KT_CHECK((q.log[i].pa_prot & 0xFFF) == UPROT_WRITE);
        KT_CHECK(nu(0x1013, q.p.as, (long)q.log[i].va, 0, 0, 0) == (long)pa);
        KT_CHECK(*(volatile uint8_t *)phys_to_virt(pa) == 1 && *((volatile uint8_t *)phys_to_virt(pa) + 1) == 0);
    }
    KT_CHECK(qproc_free(&q, &tid, 1) == 0);
    KT_CHECK(frames_free_count() == free0);
    return 0;
}

int kt_quickfill_walks(void) {
    KT_CHECK(walk((int32_t)PAGE) == 0);
    KT_CHECK(walk(-(int32_t)PAGE) == 0);
    return 0;
}

/* Pages far from one another are filled one by one. */
int kt_quickfill_sparse(void) {
    struct qproc q;
    KT_CHECK(qproc_new(&q, 8, 32 * (int32_t)PAGE, 0) == 0);
    allow(q.s, 0, 256, UPROT_WRITE);
    long tid = nu(0x1020, q.p.as, CODE_VA, STACK_TOP, 0, 0);
    KT_CHECK(next_req() == 1 && g_req[1] == GETPID && q.s->log_count == 8);
    return qproc_free(&q, &tid, 1);
}

enum { ASK_NO_RANGE, ASK_GOS_TURN, ASK_READ_ONLY, ASK_LOG_FULL };

/* What the nucleus must not decide is a fault request, as without a share. */
static int asks(int why) {
    struct qproc q;
    KT_CHECK(qproc_new(&q, 1, (int32_t)PAGE, 0) == 0);
    if (why == ASK_NO_RANGE) q.s->range[0] = (struct qf_range){ BASE + PAGE, BASE + 9 * PAGE, UPROT_WRITE };
    else allow(q.s, 0, 8, why == ASK_READ_ONLY ? 0 : UPROT_WRITE);
    if (why == ASK_GOS_TURN) q.s->owner = QF_GO;
    if (why == ASK_LOG_FULL) q.s->log_count = QF_LOG_ENTRIES;
    long tid = nu(0x1020, q.p.as, CODE_VA, STACK_TOP, 0, 0);
    KT_CHECK(next_req() == 1 && g_req[1] == FAULT(14) && g_req[2] == BASE);
    KT_CHECK(q.s->owner == (why == ASK_GOS_TURN ? QF_GO : QF_FREE));
    KT_CHECK(nu(0x1013, q.p.as, (long)BASE, 0, 0, 0) == -EFAULT);
    q.s->log_count = 0;
    q.s->owner = QF_FREE;
    return qproc_free(&q, &tid, 1);
}

int kt_quickfill_asks_go(void) {
    for (int why = ASK_NO_RANGE; why <= ASK_LOG_FULL; why++) KT_CHECK(asks(why) == 0);
    struct qproc q;                                     /* read-only memory is filled for a read */
    KT_CHECK(qproc_new(&q, 3, (int32_t)PAGE, 1) == 0);
    allow(q.s, 0, 3, 0);
    long tid = nu(0x1020, q.p.as, CODE_VA, STACK_TOP, 0, 0);
    KT_CHECK(next_req() == 1 && g_req[1] == GETPID && q.s->log_count == 3);
    return qproc_free(&q, &tid, 1);
}

#define RACE_PAGES   32u
#define RACE_THREADS 4
static uint64_t g_book[RACE_PAGES];                     /* Go's list: the frame of each page */

/* PIT-224: read under the owner word, no page is ever filled twice. */
static int read_log(struct qproc *q) {
    for (uint32_t i = 0; i < q->s->log_count; i++) {
        uint64_t at = (q->log[i].va - BASE) / PAGE;
        KT_CHECK(at < RACE_PAGES && !g_book[at]);
        g_book[at] = q->log[i].pa_prot & ~0xFFFull;
    }
    q->s->log_count = 0;
    return 0;
}

static int unmap_book(struct qproc *q) {
    for (uint32_t i = 0; i < RACE_PAGES; i++) {
        if (!g_book[i]) continue;
        KT_CHECK(nu(0x1013, q->p.as, (long)(BASE + i * PAGE), 0, 0, 0) == (long)g_book[i]);
        KT_CHECK(nu(0x1012, q->p.as, (long)(BASE + i * PAGE), 4096, 0, 0) == 0);
        nu(0x1015, (long)g_book[i], 1, 0, 0, 0);
        g_book[i] = 0;
    }
    return 0;
}

/* Go's answer to a fault: the page, if no other thread got it one meanwhile. */
static int serve_fault(struct qproc *q, uint64_t va) {
    uint64_t at = (va - BASE) / PAGE;
    KT_CHECK(at < RACE_PAGES);
    if (g_book[at]) return 0;
    long pa = nu(0x1014, 1, 0, 0, 0, 0);
    KT_CHECK(pa > 0 && nu(0x1011, q->p.as, (long)(BASE + at * PAGE), pa, 4096, UPROT_WRITE) == 0);
    g_book[at] = (uint64_t)pa;
    return 0;
}

/* PIT-225: four threads touch the same pages while they are taken away
 * again and again; at the end they are killed as they fill. Every frame
 * must be on one side's list, once, and come back. */
int kt_quickfill_beside_unmap(void) {
    uint64_t free0 = frames_free_count();
    struct qproc q;
    KT_CHECK(qproc_new(&q, RACE_PAGES, (int32_t)PAGE, 0) == 0);
    long tid[RACE_THREADS];
    for (int i = 0; i < RACE_THREADS; i++) {
        tid[i] = nu(0x1020, q.p.as, CODE_VA, STACK_TOP - 64 * i, 0, 0);
        KT_CHECK(tid[i] > 0);
    }
    uint32_t filled = 0, asked = 0;
    for (int round = 0; round < 3000; round++) {
        long n = next_req();
        share_take(q.s);
        filled += q.s->log_count;
        KT_CHECK(read_log(&q) == 0);
        for (long i = 0; i < n; i++) {
            const uint64_t *r = g_req + i * UREQ_WORDS;
            if (r[1] == GETPID) continue;
            KT_CHECK(r[1] == FAULT(14));
            asked++;
            KT_CHECK(serve_fault(&q, r[2]) == 0);
        }
        if (round % 3 == 0) {
            q.s->range[0] = (struct qf_range){ 0, 0, 0 };
            KT_CHECK(unmap_book(&q) == 0);
        }
        allow(q.s, 0, round % 7 ? RACE_PAGES : 0, UPROT_WRITE);   /* now and then all is asked for */
        share_drop(q.s);
        for (long i = 0; i < n; i++) KT_CHECK(nu(0x1022, (long)g_req[i * UREQ_WORDS], 0, 0, 0, 0) == 0);
    }
    KT_CHECK(filled > 1000 && asked > 0);
    for (int i = 0; i < RACE_THREADS; i++) KT_CHECK(nu(0x1023, tid[i], 0, 0, 0, 0) == 0);
    KT_CHECK(q.s->owner == QF_FREE);                    /* a killed thread leaves the share free */
    share_take(q.s);
    KT_CHECK(read_log(&q) == 0 && unmap_book(&q) == 0);
    share_drop(q.s);
    KT_CHECK(qproc_free(&q, tid, 0) == 0);
    KT_CHECK(frames_free_count() == free0);
    return 0;
}
