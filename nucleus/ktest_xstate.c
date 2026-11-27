/* ktest_xstate.c - W35-S02: what ptrace needs from the nucleus. The ktest
 * plays the Go kernel: it writes the upper half of a held thread's ymm0
 * through nu_uthread_xstate (0x1031) and the thread, resumed, reports what
 * it finds there; an int3 in ring 3 is a #BP fault request (DPL 3 gate)
 * with RIP past it, and the thread goes on when answered; a thread made
 * with UREGS_START_HELD asks Go before its first instruction (W35-S03). */
#include "ktest.h"
#include "ktest_nu.h"
#include "fpu.h"
#include "uspace.h"
#include "uthread.h"
#include "errno.h"
#include "lib_string.h"

#define XSTATE_PATTERN 0x1122334455667788ull

static uint8_t g_x[UXSTATE_BYTES] __attribute__((aligned(16)));

static long xstate(long tid, int write) { return nu(0x1031, tid, (long)g_x, write, 0, 0); }

/* getpid; then exit(the low quadword of ymm0's upper half) */
static const uint8_t ymm_exit[] = {
    0xB8, 39, 0, 0, 0, 0x0F, 0x05,            /* mov eax, 39 ; syscall      */
    0xC4, 0xE3, 0x7D, 0x19, 0xC1, 0x01,       /* vextractf128 xmm1, ymm0, 1 */
    0x66, 0x48, 0x0F, 0x7E, 0xC8,             /* movq rax, xmm1             */
    0x48, 0x89, 0xC7,                         /* mov rdi, rax               */
    0xB8, 60, 0, 0, 0, 0x0F, 0x05,            /* exit(rdi)                  */
    0xEB, 0xFE,
};

int kt_uthread_xstate(void) {
    struct uproc p;
    KT_CHECK(uproc_new(&p, ymm_exit, sizeof ymm_exit, CODE_VA) == 0);
    long tid = nu(0x1020, p.as, CODE_VA, STACK_TOP, 0, 0);
    KT_CHECK(tid > 0);
    KT_CHECK(next_req() == 1 && g_req[1] == 39);
    long mask = xstate(tid, 0);
    if (!fpu_has_avx()) {                                     /* no AVX: no such state */
        KT_CHECK(mask == -ENODEV);
        KT_CHECK(nu(0x1023, tid, 0, 0, 0, 0) == 0);
        KT_CHECK(uproc_free(&p) == 0);
        return 0;
    }
    KT_CHECK(mask > 0 && (mask & XSTATE_AVX) && (mask & XSTATE_X87_SSE) == XSTATE_X87_SSE);
    uint64_t bv = XSTATE_AVX, pattern = XSTATE_PATTERN;
    memcpy(g_x, &bv, 8);
    memcpy(g_x + FPU_HEADER_BYTES, &pattern, 8);
    KT_CHECK(xstate(tid, 1) == mask);
    memset(g_x, 0, sizeof g_x);
    KT_CHECK(xstate(tid, 0) == mask);
    memcpy(&bv, g_x, 8);
    memcpy(&pattern, g_x + FPU_HEADER_BYTES, 8);
    KT_CHECK((bv & XSTATE_AVX) && pattern == XSTATE_PATTERN);
    KT_CHECK(xstate(9999, 0) == -EBUSY);
    KT_CHECK(nu(0x1022, tid, 0, 0, 0, 0) == 0);              /* XRSTOR loads it */
    KT_CHECK(next_req() == 1 && g_req[1] == 60 && g_req[2] == XSTATE_PATTERN);
    KT_CHECK(nu(0x1023, tid, 0, 0, 0, 0) == 0);
    KT_CHECK(uproc_free(&p) == 0);
    return 0;
}

int kt_uthread_int3(void) {
    static const uint8_t code[] = {
        0xCC,                                 /* int3                       */
        0xB8, 60, 0, 0, 0, 0x31, 0xFF,        /* mov eax, 60 ; xor edi, edi */
        0x0F, 0x05, 0xEB, 0xFE,               /* syscall ; jmp $            */
    };
    struct uproc p;
    KT_CHECK(uproc_new(&p, code, sizeof code, CODE_VA) == 0);
    long tid = nu(0x1020, p.as, CODE_VA, STACK_TOP, 0, 0);
    KT_CHECK(tid > 0);
    KT_CHECK(next_req() == 1 && g_req[1] == FAULT(3) && g_req[3] == CODE_VA + 1);   /* not #GP: DPL 3 */
    KT_CHECK(nu(0x1022, tid, 0, 0, 0, 0) == 0);              /* resume past it */
    KT_CHECK(next_req() == 1 && g_req[1] == 60 && g_req[2] == 0);
    KT_CHECK(nu(0x1023, tid, 0, 0, 0, 0) == 0);
    KT_CHECK(uproc_free(&p) == 0);
    return 0;
}

int kt_uthread_start_held(void) {
    static const uint8_t code[] = {
        0xB8, 39, 0, 0, 0, 0x0F, 0x05,        /* mov eax, 39 ; syscall      */
        0xEB, 0xFE,                           /* jmp $                      */
    };
    static struct uregs r __attribute__((aligned(16)));
    struct uproc p;
    KT_CHECK(uproc_new(&p, code, sizeof code, CODE_VA) == 0);
    memset(&r, 0, sizeof r);
    r.rip = CODE_VA;
    r.rsp = STACK_TOP;
    r.rflags = 0x202;
    r.fx[0] = 0x7F; r.fx[1] = 0x03;                          /* FCW 0x037F */
    r.fx[24] = 0x80; r.fx[25] = 0x1F;                        /* MXCSR 0x1F80 */
    r.pad = 2;
    KT_CHECK(nu(0x1026, p.as, (long)&r, 0, 0, 0) == -EINVAL);
    r.pad = UREGS_START_HELD;
    long tid = nu(0x1026, p.as, (long)&r, 0, 0, 0);
    KT_CHECK(tid > 0);
    KT_CHECK(next_req() == 1 && g_req[1] == UREQ_INTERRUPT && g_req[2] == CODE_VA);  /* before it ran */
    KT_CHECK(nu(0x1022, tid, 0, 0, 0, 0) == 0);
    KT_CHECK(next_req() == 1 && g_req[1] == 39);
    KT_CHECK(nu(0x1023, tid, 0, 0, 0, 0) == 0);
    KT_CHECK(uproc_free(&p) == 0);
    return 0;
}
