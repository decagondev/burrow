/* ktest_quickfutex.c - futex calls the nucleus answers by itself (W55-S03,
 * quickfutex.c): a tiny process makes one futex call and then exit(answer);
 * a call left to Go shows up as the futex request itself. */
#include "ktest.h"
#include "ktest_nu.h"
#include "quickfill.h"
#include "uspace.h"
#include "uthread.h"
#include "boot.h"
#include "errno.h"
#include "lib_string.h"

#define FUTEX     202u
#define EXIT      60u
#define WORD      (STACK_VA + 0x104)        /* the upper half of an aligned pair */
#define TIME      (STACK_VA + 0x200)
#define NOWHERE   0x5000000ull              /* no page there */
#define ASKED     1                         /* no answer of a futex call used here */

static const uint8_t g_call[] = {
    0x48, 0xBF, 0, 0, 0, 0, 0, 0, 0, 0,     /* mov rdi, va      (2)  */
    0x48, 0xBE, 0, 0, 0, 0, 0, 0, 0, 0,     /* mov rsi, op      (12) */
    0xBA, 0, 0, 0, 0,                       /* mov edx, val     (21) */
    0x49, 0xBA, 0, 0, 0, 0, 0, 0, 0, 0,     /* mov r10, timeout (27) */
    0x49, 0xB9, 0, 0, 0, 0, 0, 0, 0, 0,     /* mov r9, bitset   (37) */
    0xB8, FUTEX, 0, 0, 0, 0x0F, 0x05,       /* futex                 */
    0x48, 0x89, 0xC7,                       /* mov rdi, rax          */
    0xB8, EXIT, 0, 0, 0, 0x0F, 0x05,        /* exit                  */
    0xEB, 0xFE,
};

struct ftcase {
    struct futex_args a;
    uint32_t waiters;                       /* counted at the word */
    int off;                                /* futex_on is 0 */
    long want;                              /* the answer, or ASKED */
};

static int one_call(const struct ftcase *c) {
    uint8_t code[sizeof g_call];
    memcpy(code, g_call, sizeof code);
    memcpy(code + 2, &c->a.va, 8);
    memcpy(code + 12, &c->a.op, 8);
    memcpy(code + 21, &c->a.val, 4);
    memcpy(code + 27, &c->a.timeout, 8);
    memcpy(code + 37, &c->a.bitset, 8);
    struct uproc p;
    KT_CHECK(uproc_new(&p, code, sizeof code, CODE_VA) == 0);
    uint8_t *stack = phys_to_virt((uint64_t)p.stack);
    *(uint32_t *)(stack + 0x100) = 99;      /* the word's neighbour must not be taken for it */
    *(uint32_t *)(stack + 0x104) = 7;
    ((uint64_t *)(stack + 0x200))[0] = 1;   /* 1 s; at +0x10 a bad one follows */
    ((uint64_t *)(stack + 0x200))[1] = 999999999;
    ((uint64_t *)(stack + 0x200))[2] = 1;
    ((uint64_t *)(stack + 0x200))[3] = 1000000000;
    long share_pa = nu(0x1014, 1, 0, 0, 0, 0), log_pa = nu(0x1014, 1, 0, 0, 0, 0);
    KT_CHECK(share_pa > 0 && log_pa > 0 && nu(0x103A, p.as, share_pa, log_pa, 0, 0) == 0);
    struct qf_share *s = phys_to_virt((uint64_t)share_pa);
    s->futex_on = !c->off;
    s->waiters[QF_WAITER_SLOT(c->a.va)] = c->waiters;
    long tid = nu(0x1020, p.as, CODE_VA, STACK_TOP, 0, 0);
    KT_CHECK(tid > 0 && next_req() == 1);
    if (c->want == ASKED) KT_CHECK(g_req[1] == FUTEX && g_req[2] == c->a.va);
    else KT_CHECK(g_req[1] == EXIT && (long)g_req[2] == c->want);
    KT_CHECK(nu(0x1023, tid, 0, 0, 0, 0) == 0);
    KT_CHECK(uproc_free(&p) == 0);
    nu(0x1015, share_pa, 1, 0, 0, 0);
    nu(0x1015, log_pa, 1, 0, 0, 0);
    return 0;
}

int kt_quickfutex(void) {
    enum { WAIT = 128, WAKE = 129, REQUEUE = 131, WAIT_BITSET = 137, WAKE_BITSET = 138, REALTIME = 256 };
    static const struct ftcase cases[] = {
        { { WORD, WAKE, 1, 0, 0 }, 0, 0, 0 },
        { { WORD, WAKE, 1, 0, 0 }, 1, 0, ASKED },               /* somebody waits */
        { { WORD, WAKE, 1, 0, 0 }, 0, 1, ASKED },               /* somebody watches */
        { { WORD, WAKE_BITSET, 1, 0, 1 }, 0, 0, 0 },
        { { WORD, WAKE_BITSET, 1, 0, 0 }, 0, 0, ASKED },        /* EINVAL is Go's to say */
        { { WORD + 1, WAKE, 1, 0, 0 }, 0, 0, ASKED },
        { { WORD, 1, 1, 0, 0 }, 0, 0, ASKED },                  /* not private */
        { { WORD, WAIT, 8, 0, 0 }, 0, 0, -EAGAIN },
        { { WORD, WAIT, 7, 0, 0 }, 0, 0, ASKED },               /* it must sleep */
        { { WORD, WAIT, 8, 0, 0 }, 0, 1, ASKED },
        { { WORD, WAIT, 8, TIME, 0 }, 0, 0, -EAGAIN },
        { { WORD, WAIT, 8, TIME + 16, 0 }, 0, 0, ASKED },       /* a bad timeout */
        { { WORD, WAIT, 8, NOWHERE, 0 }, 0, 0, ASKED },
        { { NOWHERE, WAIT, 8, 0, 0 }, 0, 0, ASKED },            /* a first touch, or EFAULT */
        { { WORD, WAIT_BITSET, 8, 0, 2 }, 0, 0, -EAGAIN },
        { { WORD, WAIT_BITSET | REALTIME, 8, TIME, 2 }, 0, 0, -EAGAIN },
        { { WORD, WAIT_BITSET, 8, 0, 0 }, 0, 0, ASKED },
        { { USER_VA_TOP, WAIT, 8, 0, 0 }, 0, 0, ASKED },
        { { 0xFFFFFFFF80100000ull, WAIT, 8, 0, 0 }, 0, 0, ASKED },   /* the nucleus's own memory */
        { { WORD, REQUEUE, 1, 0, 0 }, 0, 0, ASKED },
    };
    for (uint32_t i = 0; i < sizeof cases / sizeof cases[0]; i++) KT_CHECK(one_call(&cases[i]) == 0);
    return 0;
}
