/* test_golog.c - the Go kernel's output kept for the screen (nucleus/golog.c,
 * BUG-0073): short output replayed whole, the head and the newest tail
 * with a line counting what was dropped between them, nothing at all. */
#include <string.h>
#include "minitest.h"
#include "golog.h"

struct out { char text[GOLOG_HEAD_BYTES + GOLOG_TAIL_BYTES + 128]; uint32_t len; };

static void collect(void *ctx, char c) {
    struct out *o = ctx;
    o->text[o->len++] = c;
    o->text[o->len] = 0;
}

TEST(golog_short_output_whole) {
    static struct golog g;
    static struct out o;
    memset(&g, 0, sizeof g);
    memset(&o, 0, sizeof o);
    CHECK(golog_replay(&g, collect, &o) == 0 && o.len == 0);
    const char *msg = "panic: no device\n\ngoroutine 1 [running]:\n";
    for (const char *p = msg; *p; p++) golog_put(&g, *p);
    CHECK(golog_replay(&g, collect, &o) == strlen(msg));
    CHECK_STR(o.text, msg);
}

TEST(golog_head_and_tail) {
    static struct golog g;
    static struct out o;
    memset(&g, 0, sizeof g);
    memset(&o, 0, sizeof o);
    golog_put(&g, 'P');                                           /* the panic's first byte */
    for (uint32_t i = 1; i < GOLOG_HEAD_BYTES; i++) golog_put(&g, 'h');
    for (uint32_t i = 0; i < 1000; i++) golog_put(&g, 'x');       /* dropped */
    for (uint32_t i = 0; i < GOLOG_TAIL_BYTES - 1; i++) golog_put(&g, 't');
    golog_put(&g, 'E');                                           /* the newest byte */
    golog_replay(&g, collect, &o);
    CHECK(o.text[0] == 'P' && o.text[GOLOG_HEAD_BYTES - 1] == 'h');
    CHECK(strstr(o.text, "\n[... 1000 bytes not kept ...]\n") == o.text + GOLOG_HEAD_BYTES);
    CHECK(o.text[o.len - 1] == 'E' && o.text[o.len - GOLOG_TAIL_BYTES] == 't');
    CHECK(strchr(o.text, 'x') == 0);
}

TEST(golog_tail_without_a_gap) {
    static struct golog g;
    static struct out o;
    memset(&g, 0, sizeof g);
    memset(&o, 0, sizeof o);
    for (uint32_t i = 0; i < GOLOG_HEAD_BYTES + 10; i++) golog_put(&g, i < GOLOG_HEAD_BYTES ? 'h' : 'z');
    CHECK(golog_replay(&g, collect, &o) == GOLOG_HEAD_BYTES + 10);
    CHECK(strstr(o.text, "not kept") == 0 && strcmp(o.text + GOLOG_HEAD_BYTES, "zzzzzzzzzz") == 0);
}
