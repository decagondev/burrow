/* cgsched.h - the cpu controller's mechanism (W39-S05): groups of user
 * threads with a weight and a quota per period, for sched_pick.c. Pure
 * (host-tested, tests/unit/c/test_cgsched.c): no locks, no hardware; the
 * scheduler calls it with g_sched_lock held. Policy (the hierarchy, which
 * thread is in which group, the numbers) is Go's: kernel/cgroup, through
 * nu_cgroup_set/move/destroy/stat (NUCLEUS_ABI 0x1033-0x1036).
 * Docs: docs/04-plan/waves/WAVE-39-jails.md (S05). */
#ifndef BURROW_CGSCHED_H
#define BURROW_CGSCHED_H

#include <stdint.h>

#define CGS_MAX            256      /* group ids 1..255; 0 is no group */
#define CGS_WEIGHT_DEFAULT 100      /* cgroup v2's cpu.weight at nice 0 */
#define CGS_NO_QUOTA       (-1ll)

struct cgs_group {
    uint8_t  used;
    uint8_t  throttled;
    uint32_t weight;                /* 1..10000 */
    int64_t  quota_ns;              /* CPU time per period, CGS_NO_QUOTA for none */
    uint64_t period_ns;
    uint64_t period_start_ns;
    uint64_t used_ns;               /* in this period */
    uint64_t vr_ns;                 /* the group's virtual run time: time * 100 / weight */
    uint64_t throttled_at_ns;
    /* cpu.stat */
    uint64_t usage_ns, periods, throttled_periods, throttled_ns;
};

struct cgs_table { struct cgs_group g[CGS_MAX]; };

struct cgs_stat { uint64_t usage_ns, periods, throttled_periods, throttled_ns; };

/* Make or change group id (1..CGS_MAX-1): -22 (EINVAL) for a bad id, weight or period. */
int cgs_set(struct cgs_table *t, uint32_t id, uint32_t weight, int64_t quota_ns, uint64_t period_ns, uint64_t now_ns);
void cgs_destroy(struct cgs_table *t, uint32_t id);
int cgs_valid(const struct cgs_table *t, uint32_t id);

/* A thread of group id ran delta_ns. */
void cgs_charge(struct cgs_table *t, uint32_t id, uint64_t delta_ns, uint64_t now_ns);

/* Whether group id may not run now (its quota spent in this period); a
 * period that has ended gives the quota back first. */
int cgs_throttled(struct cgs_table *t, uint32_t id, uint64_t now_ns);

/* Whether running extra_ns more would spend the group's quota. */
int cgs_over(const struct cgs_table *t, uint32_t id, uint64_t extra_ns);

/* The group's virtual run time as a pick compares it, never behind floor
 * (a group that slept starts no further back than the others), with
 * stint_ns of a thread now running counted at the group's weight. */
uint64_t cgs_key(struct cgs_table *t, uint32_t id, uint64_t floor_ns, uint64_t stint_ns);

void cgs_stat(const struct cgs_table *t, uint32_t id, struct cgs_stat *out);

#endif
