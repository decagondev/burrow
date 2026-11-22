/*
 * golog.c - the Go kernel's fd 1/2 output kept for the screen (BUG-0073):
 * its first bytes and a ring of its newest, replayed on a panic.
 *
 * Pure: no I/O; host-tested (tests/unit/c/test_golog.c).
 * RULE: never calls out except through the replay's putc.
 * Docs: golog.h, docs/living/BUGS_AND_MITIGATIONS.md (BUG-0073).
 */
#include "golog.h"

void golog_put(struct golog *g, char c) {
    if (g->total_bytes < GOLOG_HEAD_BYTES) {
        g->head[g->total_bytes] = c;
    } else {
        g->tail[g->tail_next] = c;
        g->tail_next = (g->tail_next + 1) % GOLOG_TAIL_BYTES;
    }
    g->total_bytes++;
}

static uint64_t emit(void (*putc)(void *, char), void *ctx, const char *s) {
    uint64_t n = 0;
    for (; *s; s++, n++) putc(ctx, *s);
    return n;
}

/* The decimal digits of v, for the "bytes not kept" line (no kprintf here). */
static uint64_t emit_u64(void (*putc)(void *, char), void *ctx, uint64_t v) {
    char digits[21];
    int n = 0;
    do {
        digits[n++] = (char)('0' + v % 10);
        v /= 10;
    } while (v);
    for (int i = n - 1; i >= 0; i--) putc(ctx, digits[i]);
    return (uint64_t)n;
}

uint64_t golog_replay(const struct golog *g, void (*putc)(void *ctx, char c), void *ctx) {
    uint64_t head = g->total_bytes < GOLOG_HEAD_BYTES ? g->total_bytes : GOLOG_HEAD_BYTES;
    uint64_t after = g->total_bytes - head;
    uint64_t kept = after < GOLOG_TAIL_BYTES ? after : GOLOG_TAIL_BYTES;
    uint64_t out = 0;
    for (uint64_t i = 0; i < head; i++, out++) putc(ctx, g->head[i]);
    if (after > kept) {
        out += emit(putc, ctx, "\n[... ");
        out += emit_u64(putc, ctx, after - kept);
        out += emit(putc, ctx, " bytes not kept ...]\n");
    }
    uint32_t first = (uint32_t)((g->tail_next + GOLOG_TAIL_BYTES - kept) % GOLOG_TAIL_BYTES);
    for (uint64_t i = 0; i < kept; i++, out++) putc(ctx, g->tail[(first + i) % GOLOG_TAIL_BYTES]);
    return out;
}
