/* slotbits.c - searches in a slot bitmap (slotbits.h, BUG-0156): pure, and
 * host-tested in tests/unit/c/test_slotbits.c. A word at a time, so a
 * search over 4096 slots reads 64 words, not 4096 thread structures.
 * Never reads past `words`. */
#include "slotbits.h"

int32_t slotbits_next(const uint64_t *b, uint32_t words, int32_t after) {
    uint32_t i = (uint32_t)(after + 1);
    if (after < -1 || i >= words * 64u) return -1;
    uint32_t w = i >> 6;
    uint64_t m = b[w] & (~0ull << (i & 63));
    for (;;) {
        if (m) return (int32_t)(w * 64u + (uint32_t)__builtin_ctzll(m));
        if (++w >= words) return -1;
        m = b[w];
    }
}

int32_t slotbits_first_clear(const uint64_t *b, uint32_t words) {
    for (uint32_t w = 0; w < words; w++)
        if (~b[w]) return (int32_t)(w * 64u + (uint32_t)__builtin_ctzll(~b[w]));
    return -1;
}
