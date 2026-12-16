/*
 * nulog.c - see nulog.h. Called with kprintf's guard held, so one writer
 * at a time; a reader copies only below len_bytes, which is stored after
 * the bytes it covers.
 * Pure: no I/O; host-tested (tests/unit/c/test_nulog.c).
 * Docs: docs/04-plan/waves/WAVE-51-quality-of-life.md (S03).
 */
#include "nulog.h"

void nulog_put(struct nulog *l, char c) {
    uint64_t n = l->len_bytes;
    if (n >= NULOG_BYTES) {
        l->dropped_bytes++;
        return;
    }
    l->buf[n] = c;
    __asm__ volatile("" ::: "memory");   /* the byte before the length */
    l->len_bytes = n + 1;
}

static void put(void *ctx, char c) {
    struct nulog *l = ctx;
    nulog_put(l, c);
    if (l->next.putc) l->next.putc(l->next.ctx, c);
}

struct char_sink nulog_sink(struct nulog *l, struct char_sink next) {
    l->next = next;
    return (struct char_sink){ put, l };
}

uint64_t nulog_read(const struct nulog *l, uint64_t off, char *dst, uint64_t cap) {
    uint64_t n = l->len_bytes;
    __asm__ volatile("" ::: "memory");
    if (off >= n) return 0;
    uint64_t k = n - off < cap ? n - off : cap;
    for (uint64_t i = 0; i < k; i++) dst[i] = l->buf[off + i];
    return k;
}
