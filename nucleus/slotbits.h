/* slotbits.h - bitmaps over the thread table's slots (BUG-0156): which slots
 * are taken, which threads are runnable, which wait with a timeout, so the
 * scheduler visits only those instead of every one of THREADS_MAX slots.
 * Pure (no lock, no hardware): the caller serialises (sched_priv.h holds
 * g_sched_lock for every change and every look). Never reads past `words`.
 * Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0156). */
#ifndef NUCLEUS_SLOTBITS_H
#define NUCLEUS_SLOTBITS_H
#include <stdint.h>

/* Sets or clears bit i. */
static inline void slotbits_put(uint64_t *b, uint32_t i, int on) {
    if (on) b[i >> 6] |= 1ull << (i & 63);
    else b[i >> 6] &= ~(1ull << (i & 63));
}

static inline int slotbits_get(const uint64_t *b, uint32_t i) { return (int)((b[i >> 6] >> (i & 63)) & 1); }

/* The least set bit above `after` (-1: from the start), or -1 if none:
 * visit every set bit with for (i = next(b, w, -1); i >= 0; i = next(b, w, i)). */
int32_t slotbits_next(const uint64_t *b, uint32_t words, int32_t after);

/* The least clear bit, or -1 if every one of words * 64 is set. */
int32_t slotbits_first_clear(const uint64_t *b, uint32_t words);
#endif
