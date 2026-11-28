/* test_smt.c - BUG-0127: hyperthread topology from CPUID (nucleus/smt.c)
 * and placement: an idle CPU on an idle core first, and a busy thread moved
 * off a core whose hyperthreads are both busy while another core idles. */
#include "minitest.h"
#include "smt.h"

TEST(smt_shift_from_cpuid) {
    /* Intel with SMT: leaf 0xB level 1 is SMT, shift 1 */
    struct smt_cpuid intel = { .max_leaf = 0x16, .b_eax = 1, .b_ebx = 2, .b_ecx = (1u << 8) };
    CHECK(smt_shift(&intel) == 1);
    /* the E73's i5 (no SMT): leaf 0xB's first level is still SMT, shift 0 */
    struct smt_cpuid i5 = { .max_leaf = 0xD, .b_eax = 0, .b_ebx = 1, .b_ecx = (1u << 8) };
    CHECK(smt_shift(&i5) == 0);
    /* Zen 1 (the Athlon 200GE): no leaf 0xB, 0x8000001E says 2 threads a core */
    struct smt_cpuid zen1 = { .max_leaf = 0xD, .topoext = 1, .e1e_ebx = (1u << 8) | 3 };
    CHECK(smt_shift(&zen1) == 1);
    /* leaf 0xB answering zeros (reserved) falls back to AMD's leaf */
    struct smt_cpuid zeros = { .max_leaf = 0xD, .topoext = 1, .e1e_ebx = 0 };
    CHECK(smt_shift(&zeros) == 0);
    /* neither: each CPU its own core */
    struct smt_cpuid none = { .max_leaf = 0x4 };
    CHECK(smt_shift(&none) == 0);
}

TEST(smt_pick_prefers_an_idle_core) {
    uint32_t core[4] = { 0, 0, 1, 1 };
    uint8_t busy[4] = { 1, 0, 0, 0 };          /* cpu0 busy: core 0 is not idle */
    struct smt_view v = { 4, core, busy };
    uint8_t cand[4] = { 0, 1, 1, 1 };
    CHECK(smt_pick_idle(&v, cand) == 2);       /* not cpu1, cpu0's sibling */
    uint8_t busy2[4] = { 1, 0, 1, 0 };         /* both cores have a busy CPU */
    struct smt_view v2 = { 4, core, busy2 };
    uint8_t cand2[4] = { 0, 1, 0, 1 };
    CHECK(smt_pick_idle(&v2, cand2) == 1);     /* any idle CPU then */
    uint8_t none[4] = { 0, 0, 0, 0 };
    CHECK(smt_pick_idle(&v2, none) == -1);
    uint32_t flat[4] = { 0, 1, 2, 3 };         /* no SMT: the first candidate */
    struct smt_view v3 = { 4, flat, busy };
    CHECK(smt_pick_idle(&v3, cand) == 1);
}

TEST(smt_move_off_a_shared_core) {
    uint32_t core[4] = { 0, 0, 1, 1 };
    uint8_t both[4] = { 1, 1, 0, 0 };          /* BUG-0127's primes: one core, both busy */
    struct smt_view v = { 4, core, both };
    CHECK(smt_move_target(&v, 1) == 2);
    CHECK(smt_move_target(&v, 2) == -1);       /* not busy itself */
    uint8_t spread[4] = { 1, 0, 1, 0 };        /* already one a core: stay */
    struct smt_view v2 = { 4, core, spread };
    CHECK(smt_move_target(&v2, 0) == -1);
    uint8_t three[4] = { 1, 1, 1, 0 };         /* no idle core to go to */
    struct smt_view v3 = { 4, core, three };
    CHECK(smt_move_target(&v3, 0) == -1);
    uint32_t flat[4] = { 0, 1, 2, 3 };         /* no SMT: never moves */
    struct smt_view v4 = { 4, flat, both };
    CHECK(smt_move_target(&v4, 0) == -1);
}
