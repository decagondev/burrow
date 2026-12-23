/* sched_pick.c - which thread a CPU runs next (BUG-0059): the policy half of
 * the scheduler; sched.c does the switching. Everything here runs with
 * g_sched_lock held and IF=0, and must never take another lock or block.
 *
 * Every thread has a virtual run time: the CPU time it has used, placed on a
 * wake-up no further back than SLEEP_CREDIT_NS behind the least of the
 * others (g_min_vr), so a thread that mostly waits is ahead of busy ones but
 * cannot save up a long sleep. The rules, in order:
 *  - an ordinary runnable thread that has waited STARVE_NS goes first, one
 *    such pick per STARVE_GAP_NS, so threads that keep waking each other
 *    never starve it and starving ones never queue ahead of a wake-up; its
 *    turn lasts to the CPU's next tick (BUG-0279);
 *  - a kernel thread (Go's or the nucleus's) a wake-up made runnable is
 *    "woken": it goes next, and the next tick of a CPU that may run it
 *    switches to it. Once picked it keeps that priority for one slice
 *    (boost_ticks), and only one: a thread switched out within it goes on
 *    with the ticks it has left (BUG-0273). User threads are never woken:
 *    they wait for the Go kernel on every system call, so the busiest would
 *    be woken the most;
 *  - else the least virtual run time; a tick switches to a thread more than
 *    GRAN_NS behind the one running, and a slice (10 ticks) ends anyway.
 * W39-S05: a user thread in a cpu cgroup (t->cg, cgsched.h) is compared by
 * its group's virtual run time, which grows at the group's weight, so a
 * group is one entity beside the threads in none (Linux's group
 * scheduling, one level); among its threads the least run time goes first.
 * A group whose quota is spent is not runnable until its period ends, and
 * a tick switches away from a thread whose group has just spent it.
 * Docs: BUGS_AND_MITIGATIONS.md BUG-0059; ADR-0011 for the one run queue. */
#include "sched_priv.h"
#include "cgsched.h"
#include "percpu.h"
#include "time.h"

#define MS_NS           1000000ull
#define STARVE_NS       (3ull * TIMESLICE_TICKS * MS_NS)   /* 30 ms */
#define STARVE_GAP_NS   (TIMESLICE_TICKS * MS_NS)          /* 10 ms */
#define SLEEP_CREDIT_NS (5ull * MS_NS)
#define GRAN_NS         (2ull * MS_NS)
#define LEAVE_NS        (2ull * MS_NS)                      /* BUG-0127: two ticks */

static uint32_t g_cursor;      /* where a search from an idle CPU starts */
static uint32_t g_woken;       /* runnable threads marked woken */
static uint64_t g_min_vr;      /* never decreases: the least virtual run time seen */
static uint64_t g_last_starve; /* when a starving thread was last picked */
struct cgs_table g_cgsched;    /* W39-S05: the cpu cgroups */

/* Runnable, allowed on c, and not a thread c just handed to another core
 * (BUG-0127: sched.c's smt_balance; the kicked CPU gets LEAVE_NS to take it). */
static int runnable_here(const struct thread *t, const struct percpu *c, uint64_t now_ns) {
    if (t->left_cpu == c->index + 1 && now_ns - t->left_ns < LEAVE_NS) return 0;
    if (t->state != T_RUNNABLE || !sched_can_run_on(t, c->index)) return 0;
    return !t->cg || !cgs_throttled(&g_cgsched, t->cg, now_ns);   /* W39-S05: a spent quota */
}

/* What a pick compares: a thread's virtual run time, or its group's
 * (W39-S05); running is the stint it is in, if it is running. */
static uint64_t key_of(const struct thread *t, uint64_t now_ns, int running) {
    uint64_t stint = running && now_ns > t->run_start_ns ? now_ns - t->run_start_ns : 0;
    if (!t->cg) return t->vruntime_ns + stint;
    uint64_t floor = g_min_vr > SLEEP_CREDIT_NS ? g_min_vr - SLEEP_CREDIT_NS : 0;
    return cgs_key(&g_cgsched, t->cg, floor, stint);
}

/* Whether a running thread's group would spend its quota by now. */
static int spent(const struct thread *t, uint64_t now_ns) {
    return t->cg && cgs_over(&g_cgsched, t->cg, now_ns > t->run_start_ns ? now_ns - t->run_start_ns : 0);
}

static void place(struct thread *t, uint64_t now_ns, uint64_t credit_ns) {
    uint64_t floor = g_min_vr > credit_ns ? g_min_vr - credit_ns : 0;
    if (t->vruntime_ns < floor) t->vruntime_ns = floor;
    thread_set_state(t, T_RUNNABLE);
    t->runnable_ns = now_ns;
}

void sched_new(struct thread *t) {
    t->vruntime_ns = 0;
    t->cg = 0;   /* W39-S05: a slot used again is in no group */
    place(t, time_monotonic_ns(), 0);
}

static void mark_woken(struct thread *t) {
    if (t->uspace || t->woken) return;
    t->woken = 1;
    g_woken++;
}

void sched_make_woken(struct thread *t) {
    place(t, time_monotonic_ns(), SLEEP_CREDIT_NS);
    t->boost_ticks = t->uspace ? 0 : TIMESLICE_TICKS;
    mark_woken(t);
}

/* A woken runnable thread CPU c may run, or 0; cheap while there is none. */
static struct thread *find_woken(const struct percpu *c, uint64_t now_ns) {
    if (g_woken == 0) return 0;
    for (int32_t i = runnable_after((int32_t)g_cursor); i >= 0; i = runnable_after(i))
        if (g_threads[i].woken && runnable_here(&g_threads[i], c, now_ns)) return &g_threads[i];
    for (int32_t i = runnable_after(-1); i >= 0 && i <= (int32_t)g_cursor; i = runnable_after(i))
        if (g_threads[i].woken && runnable_here(&g_threads[i], c, now_ns)) return &g_threads[i];
    return 0;
}

struct pick {
    struct thread *starving, *woken, *least;
    uint64_t least_vr;
};

/* One runnable thread weighed for a pick on c. */
static void consider(struct pick *p, struct thread *t, const struct percpu *c, uint64_t now_ns, int may_starve) {
    if (!runnable_here(t, c, now_ns)) return;
    if (t->woken) {
        if (!p->woken) p->woken = t;
        return;
    }
    if (may_starve && now_ns - t->runnable_ns >= STARVE_NS &&
        (!p->starving || t->runnable_ns < p->starving->runnable_ns))
        p->starving = t;
    uint64_t key = key_of(t, now_ns, 0);
    if (key < p->least_vr || (key == p->least_vr && p->least && t->vruntime_ns < p->least->vruntime_ns)) {
        p->least = t;
        p->least_vr = key;
    }
}

/* One look in slot order after `start` at every runnable thread c may run:
 * only the runnable slots (BUG-0156), from start + 1 round to start. */
static void survey(struct pick *p, const struct percpu *c, uint32_t start, uint64_t now_ns) {
    int may_starve = now_ns - g_last_starve >= STARVE_GAP_NS;
    *p = (struct pick){0, 0, 0, ~0ull};
    for (int32_t i = runnable_after((int32_t)start); i >= 0; i = runnable_after(i))
        consider(p, &g_threads[i], c, now_ns, may_starve);
    for (int32_t i = runnable_after(-1); i >= 0 && i <= (int32_t)start; i = runnable_after(i))
        consider(p, &g_threads[i], c, now_ns, may_starve);
}

struct thread *sched_pick(struct percpu *c, struct thread *from, uint64_t now_ns) {
    struct pick p;
    survey(&p, c, from->is_idle ? g_cursor : (uint32_t)(from - g_threads), now_ns);
    int from_on = from->state == T_RUNNING && !from->is_idle && !spent(from, now_ns);   /* W39-S05 */
    uint64_t from_vr = from_on ? key_of(from, now_ns, 1) : ~0ull;
    uint64_t least = from_vr < p.least_vr ? from_vr : p.least_vr;
    if (least != ~0ull && least > g_min_vr) g_min_vr = least;
    struct thread *next = p.starving ? p.starving : p.woken;
    if (p.starving) {
        g_last_starve = now_ns;
        p.starving->starved = 1;
    }
    if (!next && from_on && (from->boost_ticks || from_vr <= p.least_vr)) return from;
    if (!next) next = p.least;
    if (!next) return from_on ? from : c->idle;
    g_cursor = (uint32_t)(next - g_threads);
    return next;
}

void sched_picked(struct thread *t, uint64_t now_ns) {
    t->run_start_ns = now_ns;
    t->left_cpu = 0;
    if (t->woken) {
        t->woken = 0;
        g_woken--;                  /* boost_ticks: what its wake-up gave it, or what is left */
    } else {
        t->boost_ticks = t->starved;    /* BUG-0279: no wake-up's interrupt ends a starved thread's turn */
    }
    t->starved = 0;
}

void sched_left(struct thread *t, uint64_t now_ns) {
    if (now_ns > t->run_start_ns) {
        t->vruntime_ns += now_ns - t->run_start_ns;
        if (t->cg) cgs_charge(&g_cgsched, t->cg, now_ns - t->run_start_ns, now_ns);   /* W39-S05 */
    }
    t->run_start_ns = now_ns;
}

void sched_preempted(struct thread *t, uint64_t now_ns) {
    thread_set_state(t, T_RUNNABLE);
    t->runnable_ns = now_ns;
    if (t->boost_ticks) mark_woken(t);   /* the rest of its slice, never a new one (BUG-0273) */
}

/* BUG-0203: a woken thread c may run is waiting (VEC_RESCHED's check). */
int sched_woken_waits(const struct percpu *c, uint64_t now_ns) { return find_woken(c, now_ns) != 0; }

/* BUG-0203: c's next tick would switch to runnable thread t by the run-time
 * rule (t more than GRAN_NS behind c's thread, which has no boost). */
int sched_tick_would_take(const struct percpu *c, const struct thread *t, uint64_t now_ns) {
    const struct thread *cur = c->current;
    if (cur->boost_ticks || !runnable_here(t, c, now_ns)) return 0;
    uint64_t limit = key_of(cur, now_ns, 1);
    return limit >= GRAN_NS && key_of(t, now_ns, 0) < limit - GRAN_NS;
}

/* BUG-0203: some runnable thread c's next tick would switch to. */
int sched_tick_would_switch(const struct percpu *c, uint64_t now_ns) {
    for (int32_t i = runnable_after(-1); i >= 0; i = runnable_after(i))
        if (sched_tick_would_take(c, &g_threads[i], now_ns)) return 1;
    return 0;
}

/* A tick: switch for a woken thread, or (unless the one running is boosted)
 * for a thread more than GRAN_NS of run time behind it. */
int sched_tick_preempts(struct percpu *c, uint64_t now_ns) {
    struct thread *cur = c->current;
    if (cur->boost_ticks) cur->boost_ticks--;
    if (find_woken(c, now_ns)) return 1;
    if (cur->boost_ticks) return 0;
    if (spent(cur, now_ns)) return 1;   /* W39-S05: its group's quota */
    uint64_t limit = key_of(cur, now_ns, 1);
    if (limit < GRAN_NS) return 0;
    limit -= GRAN_NS;
    for (int32_t i = runnable_after(-1); i >= 0; i = runnable_after(i)) {   /* BUG-0156: runnable slots only */
        const struct thread *t = &g_threads[i];
        if (runnable_here(t, c, now_ns) && key_of(t, now_ns, 0) < limit) return 1;
    }
    return 0;
}
