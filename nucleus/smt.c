/* smt.c - BUG-0127: hyperthread topology and placement (pure; smt.h).
 * Never touches hardware or takes a lock: sched.c and smp.c call it with
 * what they read. Docs: docs/living/BUGS_AND_MITIGATIONS.md BUG-0127. */
#include "smt.h"

#define LEAF_TOPOLOGY      0xBu
#define LEVEL_TYPE_SMT     1u
#define SHIFT_MASK         0x1Fu
#define E1E_THREADS_SHIFT  8u          /* EBX[15:8]: threads per core - 1 */

uint32_t smt_shift(const struct smt_cpuid *q) {
    if (q->max_leaf >= LEAF_TOPOLOGY && (q->b_ebx & 0xFFFFu) != 0 &&
        ((q->b_ecx >> 8) & 0xFFu) == LEVEL_TYPE_SMT)
        return q->b_eax & SHIFT_MASK;
    if (q->topoext) {
        uint32_t threads = ((q->e1e_ebx >> E1E_THREADS_SHIFT) & 0xFFu) + 1, shift = 0;
        while ((1u << shift) < threads) shift++;
        return shift;
    }
    return 0;
}

static int core_idle(const struct smt_view *v, uint32_t core) {
    for (uint32_t i = 0; i < v->n; i++)
        if (v->core[i] == core && v->busy[i]) return 0;
    return 1;
}

int smt_pick_idle(const struct smt_view *v, const uint8_t *cand) {
    int first = -1;
    for (uint32_t i = 0; i < v->n; i++) {
        if (!cand[i]) continue;
        if (core_idle(v, v->core[i])) return (int)i;
        if (first < 0) first = (int)i;
    }
    return first;
}

int smt_move_target(const struct smt_view *v, uint32_t self) {
    int shared = 0;
    for (uint32_t i = 0; i < v->n && !shared; i++)
        shared = i != self && v->core[i] == v->core[self] && v->busy[i];
    if (!v->busy[self] || !shared) return -1;
    for (uint32_t i = 0; i < v->n; i++)
        if (v->core[i] != v->core[self] && core_idle(v, v->core[i])) return (int)i;
    return -1;
}
