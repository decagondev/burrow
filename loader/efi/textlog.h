/*
 * textlog.h - the UEFI loader's last lines, kept for the screen (BUG-0071).
 *
 * The loader's lines go to COM1 until its own screen console starts, and most
 * PCs have no serial port, so a stop before then showed nothing but the
 * firmware's "Burrow: UEFI loader". textlog keeps the newest bytes in a ring;
 * on a panic main.c replays them through the firmware's console, as UTF-16
 * lines no wider than TEXTLOG_LINE_CHARS, oldest first, starting at the first
 * whole line still held.
 *
 * Pure: no firmware, no I/O; host-tested (tests/unit/c/test_textlog.c).
 * RULE: textlog never calls the firmware; emit does.
 * Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0071), docs/06-guides/REAL_HARDWARE.md.
 */
#ifndef LOADER_EFI_TEXTLOG_H
#define LOADER_EFI_TEXTLOG_H
#include <stdint.h>

#define TEXTLOG_BYTES      2048u
#define TEXTLOG_LINE_CHARS 78u     /* an 80-column console with room for "\r\n" */

struct textlog {
    char ring[TEXTLOG_BYTES];
    uint32_t next;                /* where the next byte goes */
    uint32_t used_bytes;          /* at most TEXTLOG_BYTES */
};

/* One UTF-16 line, ending in "\r\n" and a zero. */
typedef void (*textlog_emit)(void *ctx, const uint16_t *line);

void textlog_init(struct textlog *t);
void textlog_put(struct textlog *t, char c);
/* Every line held, oldest first; a last line without '\n' is emitted too.
 * Returns the number of lines emitted. */
uint32_t textlog_replay(const struct textlog *t, textlog_emit emit, void *ctx);
#endif
