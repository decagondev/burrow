/* PMM free list over 32 fake frames at a fake physical address. */
#include <stdlib.h>
#include "minitest.h"
#include "pmm.h"

#define FRAMES    32
#define FAKE_PHYS 0x200000ull
static unsigned char ram[FRAMES][4096] __attribute__((aligned(4096)));

static void *ram_ptr(void *env, uint64_t pa) {
    (void)env;
    if (pa < FAKE_PHYS || pa >= FAKE_PHYS + sizeof ram || (pa & 0xFFF)) abort();
    return ram[(pa - FAKE_PHYS) / 4096];
}

static const struct e820_entry map[] = {
    { FAKE_PHYS + 0x10,  FRAMES * 4096ull - 0x10, E820_USABLE,   1 },  /* unaligned start: frame 0 lost */
    { FAKE_PHYS + 0x8000, 0x1000,                 E820_RESERVED, 1 },  /* frame 8 is firmware's */
};

static struct pmm fresh(const struct pmm_range *res, uint32_t nres) {
    struct pmm p;
    pmm_init(&p, ram_ptr, 0);
    pmm_add_e820(&p, map, 2, res, nres);
    return p;
}

TEST(pmm_counts_usable_frames) {
    struct pmm p = fresh(0, 0);
    CHECK_EQ_U64(p.total_frames, FRAMES - 2);       /* minus partial frame 0 and reserved frame 8 */
    CHECK_EQ_U64(p.free_frames, FRAMES - 2);
}
TEST(pmm_never_hands_out_reserved) {
    struct pmm_range res[] = { { FAKE_PHYS + 0x3000, 0x2000 } };   /* frames 3, 4 */
    struct pmm p = fresh(res, 1);
    CHECK_EQ_U64(p.total_frames, FRAMES - 4);
    uint64_t pa;
    while ((pa = pmm_alloc(&p)) != 0) {
        CHECK(pa >= FAKE_PHYS + 0x1000);
        CHECK(pa != FAKE_PHYS + 0x3000 && pa != FAKE_PHYS + 0x4000 && pa != FAKE_PHYS + 0x8000);
        CHECK((pa & 0xFFF) == 0);
    }
    CHECK_EQ_U64(p.free_frames, 0);
}
TEST(pmm_alloc_all_free_all) {
    struct pmm p = fresh(0, 0);
    static uint64_t got[FRAMES];
    unsigned n = 0;
    uint64_t pa;
    while ((pa = pmm_alloc(&p)) != 0) {
        for (unsigned i = 0; i < n; i++) CHECK(got[i] != pa);    /* no frame twice */
        got[n++] = pa;
    }
    CHECK_EQ_U64(n, FRAMES - 2);
    CHECK_EQ_U64(pmm_alloc(&p), 0);
    for (unsigned i = 0; i < n; i++) pmm_free(&p, got[i]);
    CHECK_EQ_U64(p.free_frames, FRAMES - 2);
    CHECK(pmm_alloc(&p) == got[n - 1]);              /* LIFO */
}
static void *ram_at_zero(void *env, uint64_t pa) {   /* same buffer, pretend it starts at phys 0 */
    (void)env;
    if (pa >= sizeof ram || (pa & 0xFFF)) abort();
    return ram[pa / 4096];
}
TEST(pmm_skips_frame_zero) {
    static const struct e820_entry low[] = { { 0, 0x3000, E820_USABLE, 1 } };
    struct pmm p;
    pmm_init(&p, ram_at_zero, 0);
    pmm_add_e820(&p, low, 1, 0, 0);
    CHECK_EQ_U64(p.total_frames, 2);                 /* 0 is the "empty" sentinel */
    CHECK(pmm_alloc(&p) != 0 && pmm_alloc(&p) != 0);
    CHECK_EQ_U64(pmm_alloc(&p), 0);
}
TEST(pmm_usable_top_is_the_highest_end) {
    CHECK_EQ_U64(pmm_usable_top(map, 2), FAKE_PHYS + FRAMES * 4096ull);
    static const struct e820_entry none[] = { { 0x1000, 0x1000, E820_RESERVED, 1 } };
    CHECK_EQ_U64(pmm_usable_top(none, 1), 0);
}
TEST(pmm_find_space_skips_what_is_taken) {
    struct pmm_range res[] = { { FAKE_PHYS + 0x3000, 0x2000 } };   /* frames 3, 4 */
    /* frame 0 is partial, 1-2 too short, 3-4 reserved: 5-7 fit three frames */
    CHECK_EQ_U64(pmm_find_space(map, 2, res, 1, 3 * 4096), FAKE_PHYS + 0x5000);
    CHECK_EQ_U64(pmm_find_space(map, 2, res, 1, 2 * 4096 - 100), FAKE_PHYS + 0x1000);  /* rounded up */
    CHECK_EQ_U64(pmm_find_space(map, 2, res, 1, 8 * 4096), FAKE_PHYS + 0x9000);        /* past E820's frame 8 */
    CHECK_EQ_U64(pmm_find_space(map, 2, res, 1, FRAMES * 4096ull), 0);
    struct pmm_range taken[] = { res[0], { FAKE_PHYS + 0x5000, 0x3000 } };
    struct pmm p;                                     /* what it found is never handed out */
    pmm_init(&p, ram_ptr, 0);
    pmm_add_e820(&p, map, 2, taken, 2);
    CHECK_EQ_U64(p.total_frames, FRAMES - 7);
}

/* BUG-0074: the APs' boot tables must be below 4 GiB, and the list hands out
 * the highest frames first on a machine with RAM above it. */
TEST(pmm_alloc_below_skips_high_frames) {
    struct pmm p = fresh(0, 0);
    uint64_t total = p.free_frames;
    uint64_t limit = FAKE_PHYS + 0x5000;                 /* frames 1..4 qualify */
    uint64_t got[4];
    for (int i = 0; i < 4; i++) {
        got[i] = pmm_alloc_below(&p, limit);
        CHECK(got[i] >= FAKE_PHYS + 0x1000 && got[i] < limit);
    }
    CHECK_EQ_U64(pmm_alloc_below(&p, limit), 0);         /* none left below it */
    CHECK_EQ_U64(p.free_frames, total - 4);
    uint64_t pa, n = 0;
    while ((pa = pmm_alloc(&p)) != 0) {                  /* the list is still whole */
        CHECK(pa >= limit);
        n++;
    }
    CHECK_EQ_U64(n, total - 4);
    for (int i = 0; i < 4; i++) pmm_free(&p, got[i]);
    CHECK_EQ_U64(pmm_alloc_below(&p, FAKE_PHYS), 0);     /* nothing below the RAM */
}
