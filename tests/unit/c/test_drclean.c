/* test_drclean.c - a user thread's debug registers (nucleus/drclean.c,
 * W35-S06): a data watchpoint and an execute breakpoint kept, global enable
 * bits made local, DR7 0 with nothing enabled; kernel addresses, enabled
 * I/O breakpoints, GD and reserved bits refused. */
#include "minitest.h"
#include "drclean.h"
#include "errno.h"

#define TOP 0x0000800000000000ull

TEST(drclean_keeps_what_gdb_sets) {
    uint64_t out[DR_COUNT];
    /* DR0 a 4-byte write watch (L0, R/W 01, LEN 11), DR1 an execute break (G1) */
    uint64_t in[DR_COUNT] = { 0x404010, 0x401155, 0, 0, 0x1 | (0x1ull << 16) | (0x3ull << 18) | 0x8 };
    CHECK(dr_clean(in, out, TOP) == 0);
    CHECK(out[0] == 0x404010 && out[1] == 0x401155);
    CHECK(out[DR7_INDEX] == (0x1 | 0x4 | (0x1ull << 16) | (0x3ull << 18)));   /* G1 became L1 */
    uint64_t off[DR_COUNT] = { 0x404010, 0, 0, 0, (0x1ull << 16) | 0x300 };   /* fields, LE/GE, nothing on */
    CHECK(dr_clean(off, out, TOP) == 0 && out[DR7_INDEX] == 0);
}

TEST(drclean_refusals) {
    uint64_t out[DR_COUNT];
    uint64_t kernel[DR_COUNT] = { 0xFFFFFFFF80100000ull, 0, 0, 0, 0x1 };
    CHECK(dr_clean(kernel, out, TOP) == -EINVAL);
    uint64_t io[DR_COUNT] = { 0x60, 0, 0, 0, 0x1 | (0x2ull << 16) };
    CHECK(dr_clean(io, out, TOP) == -EINVAL);
    uint64_t io_off[DR_COUNT] = { 0x60, 0, 0, 0, 0x4 | (0x2ull << 16) };    /* DR0's I/O type, DR1 on */
    CHECK(dr_clean(io_off, out, TOP) == 0);
    uint64_t gd[DR_COUNT] = { 0, 0, 0, 0, 0x1 | (1ull << 13) };
    CHECK(dr_clean(gd, out, TOP) == -EINVAL);
    uint64_t high[DR_COUNT] = { 0, 0, 0, 0, 0x1 | (1ull << 32) };
    CHECK(dr_clean(high, out, TOP) == -EINVAL);
}
