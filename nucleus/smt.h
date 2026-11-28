/* smt.h - BUG-0127: which CPUs share a core (hyperthreads), and where the
 * scheduler should put work so two busy threads do not share a core while
 * another core idles. Pure (smt.c): no hardware, no locks; sched.c fills
 * the arrays under g_sched_lock and smp.c gives each CPU its core.
 * Docs: docs/living/BUGS_AND_MITIGATIONS.md BUG-0127; ADR-0011. */
#ifndef BURROW_NUCLEUS_SMT_H
#define BURROW_NUCLEUS_SMT_H
#include <stdint.h>

/* CPUID's answers smt_shift reads (smp.c asks the CPU). */
struct smt_cpuid {
    uint32_t max_leaf;              /* leaf 0's EAX */
    uint32_t b_eax, b_ebx, b_ecx;   /* leaf 0xB, subleaf 0 */
    int      topoext;               /* AMD: leaf 0x80000001 ECX bit 22 */
    uint32_t e1e_ebx;               /* AMD: leaf 0x8000001E EBX */
};

/* How many low bits of an APIC ID name the thread within its core: Intel's
 * (and later AMD's) leaf 0xB when its first level is SMT, else AMD's
 * threads per core from leaf 0x8000001E, else 0 (each CPU a core). */
uint32_t smt_shift(const struct smt_cpuid *q);

/* The CPUs as the scheduler sees them, n of them: core[i] (APIC ID >>
 * shift), busy[i] (running a thread, or kicked to run one). */
struct smt_view {
    uint32_t n;
    const uint32_t *core;
    const uint8_t *busy;
};

/* Of the candidates (cand[i] nonzero: idle and allowed), one on a core with
 * no busy CPU if there is one, else the first; -1 if none. */
int smt_pick_idle(const struct smt_view *v, const uint8_t *cand);

/* CPU self is busy and so is a CPU on its core: a CPU on a core with none
 * busy, which should take self's thread, or -1. */
int smt_move_target(const struct smt_view *v, uint32_t self);

#endif
