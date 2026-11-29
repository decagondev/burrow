/* test_cgsched.c - W39-S05: the cpu controller's arithmetic
 * (nucleus/cgsched.c): weights scale a group's virtual run time, a quota
 * throttles a group until its period ends, cpu.stat's counts, refusals. */
#include "minitest.h"
#include "cgsched.h"

#define MS 1000000ull

static struct cgs_table tab;

TEST(cgsched_weights_scale_virtual_time) {
    tab = (struct cgs_table){0};
    CHECK(cgs_set(&tab, 1, 100, CGS_NO_QUOTA, 100 * MS, 0) == 0);
    CHECK(cgs_set(&tab, 2, 300, CGS_NO_QUOTA, 100 * MS, 0) == 0);
    cgs_charge(&tab, 1, 30 * MS, 30 * MS);
    cgs_charge(&tab, 2, 30 * MS, 30 * MS);
    CHECK(cgs_key(&tab, 1, 0, 0) == 30 * MS);
    CHECK(cgs_key(&tab, 2, 0, 0) == 10 * MS); /* three times the weight: a third of the time */
    CHECK(cgs_key(&tab, 2, 0, 3 * MS) == 11 * MS); /* a running stint at its weight */
    CHECK(cgs_key(&tab, 2, 20 * MS, 0) == 20 * MS); /* never behind the floor */
}

TEST(cgsched_quota_throttles_until_the_period_ends) {
    tab = (struct cgs_table){0};
    CHECK(cgs_set(&tab, 5, 100, 25 * MS, 100 * MS, 0) == 0);
    CHECK(!cgs_over(&tab, 5, 20 * MS));
    CHECK(cgs_over(&tab, 5, 25 * MS));
    cgs_charge(&tab, 5, 20 * MS, 20 * MS);
    CHECK(!cgs_throttled(&tab, 5, 20 * MS));
    cgs_charge(&tab, 5, 6 * MS, 26 * MS);
    CHECK(cgs_throttled(&tab, 5, 30 * MS));
    CHECK(cgs_throttled(&tab, 5, 99 * MS));
    CHECK(!cgs_throttled(&tab, 5, 100 * MS)); /* the next period */
    struct cgs_stat st;
    cgs_stat(&tab, 5, &st);
    CHECK(st.usage_ns == 26 * MS && st.periods == 1 && st.throttled_periods == 1 && st.throttled_ns == 74 * MS);
    cgs_charge(&tab, 5, 5 * MS, 350 * MS); /* periods that passed idle are counted */
    cgs_stat(&tab, 5, &st);
    CHECK(st.periods == 3);
}

TEST(cgsched_refusals_and_no_group) {
    tab = (struct cgs_table){0};
    CHECK(cgs_set(&tab, 0, 100, CGS_NO_QUOTA, 100 * MS, 0) < 0);
    CHECK(cgs_set(&tab, CGS_MAX, 100, CGS_NO_QUOTA, 100 * MS, 0) < 0);
    CHECK(cgs_set(&tab, 3, 0, CGS_NO_QUOTA, 100 * MS, 0) < 0);
    CHECK(cgs_set(&tab, 3, 100, 500, 100 * MS, 0) < 0);          /* a quota under 1 ms */
    CHECK(cgs_set(&tab, 3, 100, CGS_NO_QUOTA, 500, 0) < 0);      /* a period under 1 ms */
    CHECK(!cgs_throttled(&tab, 3, 0) && !cgs_over(&tab, 3, 1ull << 40)); /* no group: never held */
    CHECK(cgs_set(&tab, 3, 100, 2 * MS, 10 * MS, 0) == 0);
    cgs_charge(&tab, 3, 3 * MS, 3 * MS);
    CHECK(cgs_throttled(&tab, 3, 4 * MS));
    CHECK(cgs_set(&tab, 3, 100, CGS_NO_QUOTA, 10 * MS, 5 * MS) == 0); /* the quota lifted: free at once */
    CHECK(!cgs_throttled(&tab, 3, 5 * MS));
    cgs_destroy(&tab, 3);
    CHECK(!cgs_valid(&tab, 3));
}
