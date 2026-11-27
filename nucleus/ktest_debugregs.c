/* ktest_debugregs.c - W35-S06: hardware watchpoints for user threads. The
 * ktest plays the Go kernel: a thread started held gets a 4-byte write
 * watch on its stack through nu_uthread_debugregs (0x1032), refused for a
 * kernel address or an I/O breakpoint; resumed, its store is a #DB fault
 * request whose first argument is DR6 with B0 set and whose RIP is past
 * the store; answered, it goes on to getpid; cleared, a second store does
 * not trap. Docs: docs/02-architecture/NUCLEUS_ABI.md. */
#include "ktest.h"
#include "ktest_nu.h"
#include "uspace.h"
#include "uthread.h"
#include "drclean.h"
#include "errno.h"
#include "lib_string.h"

#define WATCH_VA  (STACK_TOP - 64)
#define DR7_W4_0  (0x1ull | (0x1ull << 16) | (0x3ull << 18))   /* L0, R/W write, LEN 4 */

static uint64_t g_dr[DR_COUNT];

static long debugregs(long tid, int write) { return nu(0x1032, tid, (long)g_dr, write, 0, 0); }

int kt_uthread_debugregs(void) {
    static const uint8_t code[] = {
        0x89, 0x44, 0x24, 0xC0,               /* mov [rsp-64], eax          */
        0xB8, 39, 0, 0, 0, 0x0F, 0x05,        /* mov eax, 39 ; syscall      */
        0x89, 0x44, 0x24, 0xC0,               /* mov [rsp-64], eax          */
        0xB8, 39, 0, 0, 0, 0x0F, 0x05,        /* mov eax, 39 ; syscall      */
        0xEB, 0xFE,                           /* jmp $                      */
    };
    static struct uregs r __attribute__((aligned(16)));
    struct uproc p;
    KT_CHECK(uproc_new(&p, code, sizeof code, CODE_VA) == 0);
    memset(&r, 0, sizeof r);
    r.rip = CODE_VA, r.rsp = STACK_TOP, r.rflags = 0x202;
    r.fx[0] = 0x7F; r.fx[1] = 0x03;                          /* FCW 0x037F */
    r.fx[24] = 0x80; r.fx[25] = 0x1F;                        /* MXCSR 0x1F80 */
    r.pad = UREGS_START_HELD;
    long tid = nu(0x1026, p.as, (long)&r, 0, 0, 0);
    KT_CHECK(tid > 0 && next_req() == 1 && g_req[1] == UREQ_INTERRUPT);
    KT_CHECK(debugregs(tid, 0) == 0 && g_dr[DR7_INDEX] == 0);   /* a new thread has none */
    memset(g_dr, 0, sizeof g_dr);
    g_dr[0] = 0xFFFFFFFF80100000ull, g_dr[DR7_INDEX] = DR7_W4_0;
    KT_CHECK(debugregs(tid, 1) == -EINVAL);                     /* a kernel address */
    g_dr[0] = WATCH_VA, g_dr[DR7_INDEX] = 0x1 | (0x2ull << 16);
    KT_CHECK(debugregs(tid, 1) == -EINVAL);                     /* an I/O breakpoint */
    g_dr[DR7_INDEX] = DR7_W4_0;
    KT_CHECK(debugregs(tid, 1) == 0);
    memset(g_dr, 0, sizeof g_dr);
    KT_CHECK(debugregs(tid, 0) == 0 && g_dr[0] == WATCH_VA && g_dr[DR7_INDEX] == DR7_W4_0);
    KT_CHECK(nu(0x1022, tid, 0, 0, 0, 0) == 0);                 /* run: the store traps */
    KT_CHECK(next_req() == 1 && g_req[1] == (UREQ_FAULT | 1));
    KT_CHECK((g_req[2] & DR6_TRAPS) == 1 && g_req[3] == CODE_VA + 4);   /* DR6 B0, after the store */
    KT_CHECK(nu(0x1022, tid, 0, 0, 0, 0) == 0);                 /* resume */
    KT_CHECK(next_req() == 1 && g_req[1] == 39);
    memset(g_dr, 0, sizeof g_dr);
    KT_CHECK(debugregs(tid, 1) == 0);                           /* cleared: the second store runs */
    KT_CHECK(nu(0x1022, tid, 0, 0, 0, 0) == 0);
    KT_CHECK(next_req() == 1 && g_req[1] == 39);
    KT_CHECK(nu(0x1022, tid, 0, 0, 0, 0) == 0);
    KT_CHECK(nu(0x1023, tid, 0, 0, 0, 0) == 0);
    KT_CHECK(uproc_free(&p) == 0);
    return 0;
}
