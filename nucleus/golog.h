/*
 * golog.h - what the Go kernel wrote to fds 1 and 2, kept for the screen
 * (BUG-0073). The Go kernel prints a panic or a fatal error on fd 2, which
 * the nucleus sends to COM1 alone; on a PC without a serial port the reason
 * was lost, and the screen said only "the Go kernel exited with status 2".
 * golog keeps the first GOLOG_HEAD_BYTES (a panic's message and its first
 * goroutine come first) and the newest GOLOG_TAIL_BYTES, and screen.c
 * replays them above the nucleus's PANIC line.
 *
 * Pure: no I/O, host-tested (tests/unit/c/test_golog.c). Not locked: the
 * caller (sys_write, under kprint_enter) serialises writers.
 * Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0073), REAL_HARDWARE.md.
 */
#ifndef NUCLEUS_GOLOG_H
#define NUCLEUS_GOLOG_H
#include <stdint.h>

#define GOLOG_HEAD_BYTES 1280u
#define GOLOG_TAIL_BYTES 768u

struct golog {
    char head[GOLOG_HEAD_BYTES];
    char tail[GOLOG_TAIL_BYTES];   /* a ring of the bytes after the head */
    uint32_t tail_next;            /* where the next tail byte goes */
    uint64_t total_bytes;          /* every byte ever put */
};

void golog_put(struct golog *g, char c);
/* The head, then, when bytes were dropped between them, a line saying how
 * many, then the tail from its oldest byte; each through putc. Returns the
 * bytes emitted (0: nothing was ever put). */
uint64_t golog_replay(const struct golog *g, void (*putc)(void *ctx, char c), void *ctx);
#endif
