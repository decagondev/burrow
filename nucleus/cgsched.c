/* cgsched.c - the cpu controller's arithmetic (W39-S05): a group's
 * virtual run time grows by its threads' CPU time scaled by
 * CGS_WEIGHT_DEFAULT/weight, so groups that keep the CPUs busy share them
 * as their weights say; a group with a quota is throttled once its threads
 * have used it in the current period, until the period ends. Pure: it
 * never locks, blocks or touches hardware (cgsched.h).
 * Docs: docs/04-plan/waves/WAVE-39-jails.md (S05). */
#include "cgsched.h"

#define EINVAL_ 22

int cgs_valid(const struct cgs_table *t, uint32_t id) { return id > 0 && id < CGS_MAX && t->g[id].used; }

int cgs_set(struct cgs_table *t, uint32_t id, uint32_t weight, int64_t quota_ns, uint64_t period_ns, uint64_t now_ns) {
    if (id == 0 || id >= CGS_MAX || weight < 1 || weight > 10000 || period_ns < 1000000ull ||
        period_ns > 1000000000ull || (quota_ns != CGS_NO_QUOTA && quota_ns < 1000000ll))
        return -EINVAL_;
    struct cgs_group *g = &t->g[id];
    if (!g->used) {
        *g = (struct cgs_group){0};
        g->used = 1;
        g->period_start_ns = now_ns;
    }
    g->weight = weight;
    g->quota_ns = quota_ns;
    g->period_ns = period_ns;
    if (quota_ns == CGS_NO_QUOTA && g->throttled) {
        g->throttled = 0;
        g->throttled_ns += now_ns - g->throttled_at_ns;
    }
    return 0;
}

void cgs_destroy(struct cgs_table *t, uint32_t id) {
    if (id > 0 && id < CGS_MAX) t->g[id] = (struct cgs_group){0};
}

void cgs_charge(struct cgs_table *t, uint32_t id, uint64_t delta_ns, uint64_t now_ns) {
    if (!cgs_valid(t, id)) return;
    struct cgs_group *g = &t->g[id];
    g->usage_ns += delta_ns;
    g->vr_ns += delta_ns * CGS_WEIGHT_DEFAULT / g->weight;
    cgs_throttled(t, id, now_ns);   /* a period that ended while it ran starts afresh */
    g->used_ns += delta_ns;
    if (g->quota_ns != CGS_NO_QUOTA && g->used_ns >= (uint64_t)g->quota_ns && !g->throttled) {
        g->throttled = 1;
        g->throttled_periods++;
        g->throttled_at_ns = now_ns;
    }
}

int cgs_throttled(struct cgs_table *t, uint32_t id, uint64_t now_ns) {
    if (!cgs_valid(t, id)) return 0;
    struct cgs_group *g = &t->g[id];
    if (now_ns >= g->period_start_ns + g->period_ns) {
        uint64_t n = (now_ns - g->period_start_ns) / g->period_ns;
        g->periods += n;
        g->period_start_ns += n * g->period_ns;
        g->used_ns = 0;
        if (g->throttled) {
            g->throttled = 0;
            g->throttled_ns += now_ns - g->throttled_at_ns;
        }
    }
    return g->throttled;
}

int cgs_over(const struct cgs_table *t, uint32_t id, uint64_t extra_ns) {
    if (!cgs_valid(t, id)) return 0;
    const struct cgs_group *g = &t->g[id];
    return g->throttled || (g->quota_ns != CGS_NO_QUOTA && g->used_ns + extra_ns >= (uint64_t)g->quota_ns);
}

uint64_t cgs_key(struct cgs_table *t, uint32_t id, uint64_t floor_ns, uint64_t stint_ns) {
    if (!cgs_valid(t, id)) return floor_ns;
    struct cgs_group *g = &t->g[id];
    if (g->vr_ns < floor_ns) g->vr_ns = floor_ns;
    return g->vr_ns + stint_ns * CGS_WEIGHT_DEFAULT / g->weight;
}

void cgs_stat(const struct cgs_table *t, uint32_t id, struct cgs_stat *out) {
    *out = (struct cgs_stat){0};
    if (!cgs_valid(t, id)) return;
    const struct cgs_group *g = &t->g[id];
    out->usage_ns = g->usage_ns;
    out->periods = g->periods;
    out->throttled_periods = g->throttled_periods;
    out->throttled_ns = g->throttled_ns;
}
