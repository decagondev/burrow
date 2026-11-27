/* drclean.h - W35-S06: the debug registers a user thread may hold (pure;
 * drclean.c). DR_COUNT values in this order: DR0-DR3 (addresses) and DR7
 * (control), as nu_uthread_debugregs (NUCLEUS_ABI 0x1032) copies them.
 * Docs: docs/02-architecture/NUCLEUS_ABI.md. */
#ifndef BURROW_NUCLEUS_DRCLEAN_H
#define BURROW_NUCLEUS_DRCLEAN_H
#include <stdint.h>

#define DR_COUNT     5u            /* DR0-DR3, DR7 */
#define DR7_INDEX    4u
#define DR6_TRAPS    0xFull        /* B0-B3: which address register hit */
#define DR6_STEP     (1ull << 14)  /* BS: a single step (TF) */
#define DR6_RESET    0xFFFF0FF0ull /* DR6 with no status bit set */

/* dr_clean copies in to out as the CPU may load it for a ring-3 thread:
 * every address below user_top, the global enable bits turned into local
 * ones (a thread's registers are loaded at each switch), LE and GE dropped,
 * and DR7 0 when nothing is enabled. -EINVAL for a kernel address, an I/O
 * breakpoint (R/W 10) that is enabled, or any other bit set (GD among
 * them, which would fault the kernel's own moves to the registers). */
int dr_clean(const uint64_t in[DR_COUNT], uint64_t out[DR_COUNT], uint64_t user_top);

#endif
