/* test_nulog.c - the nucleus's lines kept for the boot log (nucleus/nulog.c,
 * W51-S03): bytes kept and passed on, read from an offset, the end counted. */
#include <stdlib.h>
#include <string.h>
#include "minitest.h"
#include "nulog.h"

static char g_out[64];
static int g_out_n;
static void out_putc(void *ctx, char c) { (void)ctx; if (g_out_n < 64) g_out[g_out_n++] = c; }

TEST(nulog_keeps_and_passes_on) {
    struct nulog *l = calloc(1, sizeof *l);
    g_out_n = 0;
    struct char_sink s = nulog_sink(l, (struct char_sink){ out_putc, 0 });
    for (const char *p = "[nucleus] ok\n"; *p; p++) s.putc(s.ctx, *p);
    CHECK(g_out_n == 13 && memcmp(g_out, "[nucleus] ok\n", 13) == 0);
    char d[32];
    CHECK(nulog_read(l, 0, d, sizeof d) == 13 && memcmp(d, "[nucleus] ok\n", 13) == 0);
    CHECK(nulog_read(l, 10, d, 2) == 2 && memcmp(d, "ok", 2) == 0);
    CHECK(nulog_read(l, 13, d, sizeof d) == 0);
    CHECK(nulog_read(l, 99, d, sizeof d) == 0);
    free(l);
}

TEST(nulog_full_counts) {
    struct nulog *l = calloc(1, sizeof *l);
    for (uint32_t i = 0; i < NULOG_BYTES + 5; i++) nulog_put(l, 'x');
    CHECK(l->len_bytes == NULOG_BYTES && l->dropped_bytes == 5);
    char d[8];
    CHECK(nulog_read(l, NULOG_BYTES - 3, d, sizeof d) == 3);
    free(l);
}
