/* drclean.c - W35-S06: what a user thread's debug registers may hold
 * (drclean.h): the nucleus loads them for that thread only, so a value
 * must never let a breakpoint watch kernel memory or I/O ports, or make the
 * CPU fault on the kernel's own debug-register moves (GD). Pure: no
 * hardware access; host-tested (tests/unit/c/test_drclean.c). Linux's own
 * rules (alignment, lengths) are the Go kernel's (kernel/proc/ptracedr.go).
 * Docs: docs/02-architecture/NUCLEUS_ABI.md (0x1032). */
#include "drclean.h"
#include "errno.h"

#define DR7_LOCAL   0x55ull         /* L0-L3 */
#define DR7_GLOBAL  0xAAull         /* G0-G3 */
#define DR7_EXACT   0x300ull        /* LE, GE: ignored by the CPU, dropped */
#define DR7_FIELDS  0xFFFF0000ull   /* R/W and LEN of each register */
#define RW_IO       2u

int dr_clean(const uint64_t in[DR_COUNT], uint64_t out[DR_COUNT], uint64_t user_top) {
    uint64_t dr7 = in[DR7_INDEX];
    if (dr7 & ~(DR7_FIELDS | DR7_LOCAL | DR7_GLOBAL | DR7_EXACT)) return -EINVAL;
    uint64_t enable = (dr7 & DR7_LOCAL) | ((dr7 & DR7_GLOBAL) >> 1);
    for (unsigned i = 0; i < 4; i++) {
        if (in[i] >= user_top) return -EINVAL;
        unsigned rw = (unsigned)(dr7 >> (16 + 4 * i)) & 3u;
        if ((enable >> (2 * i)) & 1u && rw == RW_IO) return -EINVAL;
        out[i] = in[i];
    }
    out[DR7_INDEX] = enable ? (dr7 & DR7_FIELDS) | enable : 0;
    return 0;
}
