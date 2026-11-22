/*
 * textlog.c - the UEFI loader's last lines, kept for the screen (BUG-0071):
 * a ring of the newest bytes, replayed as UTF-16 lines for the firmware's
 * console when the loader stops before its own screen console starts.
 *
 * Pure: no firmware, no I/O; host-tested (tests/unit/c/test_textlog.c).
 * RULE: never calls the firmware; the emit callback does.
 * Docs: loader/efi/textlog.h, docs/living/BUGS_AND_MITIGATIONS.md (BUG-0071).
 */
#include "textlog.h"

void textlog_init(struct textlog *t) {
    t->next = 0;
    t->used_bytes = 0;
}

void textlog_put(struct textlog *t, char c) {
    t->ring[t->next] = c;
    t->next = (t->next + 1) % TEXTLOG_BYTES;
    if (t->used_bytes < TEXTLOG_BYTES) t->used_bytes++;
}

static char byte_at(const struct textlog *t, uint32_t i) {   /* i: 0 = oldest held */
    uint32_t first = (t->next + TEXTLOG_BYTES - t->used_bytes) % TEXTLOG_BYTES;
    return t->ring[(first + i) % TEXTLOG_BYTES];
}

static void finish(uint16_t *line, uint32_t n, textlog_emit emit, void *ctx) {
    line[n] = '\r';
    line[n + 1] = '\n';
    line[n + 2] = 0;
    emit(ctx, line);
}

uint32_t textlog_replay(const struct textlog *t, textlog_emit emit, void *ctx) {
    uint16_t line[TEXTLOG_LINE_CHARS + 3];
    uint32_t i = 0, n = 0, lines = 0;
    if (t->used_bytes == TEXTLOG_BYTES)            /* wrapped: skip the cut first line */
        while (i < t->used_bytes && byte_at(t, i++) != '\n') { }
    for (; i < t->used_bytes; i++) {
        char c = byte_at(t, i);
        if (c == '\n' || n == TEXTLOG_LINE_CHARS) {
            finish(line, n, emit, ctx);
            lines++;
            n = 0;
            if (c == '\n') continue;
        }
        if (c == '\r') continue;
        line[n++] = (uint16_t)((unsigned char)c < 0x80 && (unsigned char)c >= 0x20 ? c : '?');
    }
    if (n) {
        finish(line, n, emit, ctx);
        lines++;
    }
    return lines;
}
