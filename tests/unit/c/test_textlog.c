/* test_textlog.c - the UEFI loader's kept lines (loader/efi/textlog.c,
 * BUG-0071): lines replayed as UTF-16 with "\r\n", a last line without a
 * newline, long lines split, odd bytes made '?', and a wrapped ring starting
 * at its first whole line. */
#include <string.h>
#include "minitest.h"
#include "textlog.h"

struct seen { char text[8192]; uint32_t len; };

static void collect(void *ctx, const uint16_t *line) {
    struct seen *s = ctx;
    for (uint32_t i = 0; line[i]; i++) s->text[s->len++] = (char)line[i];
    s->text[s->len] = 0;
}

static void put_all(struct textlog *t, const char *s) {
    while (*s) textlog_put(t, *s++);
}

TEST(textlog_replays_lines) {
    static struct textlog t;
    static struct seen s;
    textlog_init(&t);
    memset(&s, 0, sizeof s);
    CHECK(textlog_replay(&t, collect, &s) == 0 && s.len == 0);
    put_all(&t, "[efi] hello\n[efi] PANIC: x\x01y\npartial");
    CHECK(textlog_replay(&t, collect, &s) == 3);
    CHECK(strcmp(s.text, "[efi] hello\r\n[efi] PANIC: x?y\r\npartial\r\n") == 0);
}

TEST(textlog_splits_long_lines) {
    static struct textlog t;
    static struct seen s;
    textlog_init(&t);
    memset(&s, 0, sizeof s);
    for (uint32_t i = 0; i < TEXTLOG_LINE_CHARS + 5; i++) textlog_put(&t, 'a');
    textlog_put(&t, '\n');
    CHECK(textlog_replay(&t, collect, &s) == 2);
    CHECK(s.len == TEXTLOG_LINE_CHARS + 2 + 5 + 2);
    CHECK(s.text[TEXTLOG_LINE_CHARS] == '\r' && strcmp(s.text + TEXTLOG_LINE_CHARS + 2, "aaaaa\r\n") == 0);
}

TEST(textlog_wraps_to_a_whole_line) {
    static struct textlog t;
    static struct seen s;
    textlog_init(&t);
    memset(&s, 0, sizeof s);
    for (uint32_t i = 0; i < 1000; i++) put_all(&t, "0123456789\n");   /* 11 bytes a line */
    put_all(&t, "last line\n");
    CHECK(t.used_bytes == TEXTLOG_BYTES);
    uint32_t lines = textlog_replay(&t, collect, &s);
    CHECK(lines == 186);   /* 2048 bytes: a cut "89" line, 185 lines of 11, "last line" */
    CHECK(strncmp(s.text, "0123456789\r\n", 12) == 0);
    CHECK(s.len >= 11 && strcmp(s.text + s.len - 11, "last line\r\n") == 0);
}
