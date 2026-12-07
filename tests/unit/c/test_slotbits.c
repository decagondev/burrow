/* test_slotbits.c - nucleus/slotbits.c (BUG-0156): set bits visited once each
 * in order from any point, across word boundaries, the last word included;
 * the first clear bit; an empty and a full map. */
#include "minitest.h"
#include "slotbits.h"

static uint64_t g_b[4];

void test_slotbits_visits_each_set_bit(void) {
    for (int w = 0; w < 4; w++) g_b[w] = 0;
    uint32_t want[] = {0, 5, 63, 64, 130, 255};
    for (unsigned k = 0; k < sizeof want / sizeof want[0]; k++) slotbits_put(g_b, want[k], 1);
    unsigned n = 0;
    for (int32_t i = slotbits_next(g_b, 4, -1); i >= 0; i = slotbits_next(g_b, 4, i)) {
        CHECK(n < sizeof want / sizeof want[0]);
        CHECK((uint32_t)i == want[n]);
        n++;
    }
    CHECK(n == sizeof want / sizeof want[0]);
    CHECK(slotbits_next(g_b, 4, 63) == 64);
    CHECK(slotbits_next(g_b, 4, 130) == 255);
    CHECK(slotbits_next(g_b, 4, 255) == -1);
    CHECK(slotbits_next(g_b, 4, 300) == -1);
    slotbits_put(g_b, 64, 0);
    CHECK(slotbits_get(g_b, 64) == 0);
    CHECK(slotbits_next(g_b, 4, 63) == 130);
}

void test_slotbits_first_clear(void) {
    for (int w = 0; w < 4; w++) g_b[w] = 0;
    CHECK(slotbits_first_clear(g_b, 4) == 0);
    CHECK(slotbits_next(g_b, 4, -1) == -1);
    g_b[0] = ~0ull;
    g_b[1] = 0x7;
    CHECK(slotbits_first_clear(g_b, 4) == 67);
    for (int w = 0; w < 4; w++) g_b[w] = ~0ull;
    CHECK(slotbits_first_clear(g_b, 4) == -1);
}
