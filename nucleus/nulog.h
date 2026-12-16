/*
 * nulog.h - the nucleus's own lines kept for the Go kernel's boot log
 * (W51-S03, E32.F05): every byte kprintf writes, up to NULOG_BYTES, which
 * nu_klog_read (NUCLEUS_ABI 0x1039) copies out, so /var/log/boot.log has
 * the nucleus's start on a PC with no COM1.
 * Pure: no I/O; host-tested (tests/unit/c/test_nulog.c).
 * RULE: put never blocks and never fails; bytes past the end are counted.
 * Docs: docs/04-plan/waves/WAVE-51-quality-of-life.md (S03).
 */
#ifndef NUCLEUS_NULOG_H
#define NUCLEUS_NULOG_H
#include <stdint.h>
#include "char_sink.h"

#define NULOG_BYTES (32u * 1024u)

struct nulog {
    char buf[NULOG_BYTES];
    volatile uint64_t len_bytes;     /* stored after the bytes below it */
    uint64_t dropped_bytes;
    struct char_sink next;           /* where the bytes go on to (serial, screen) */
};

/* nulog_put: keep c if there is room, else count it. */
void nulog_put(struct nulog *l, char c);

/* nulog_sink: a sink keeping each byte in l, then passing it to next. */
struct char_sink nulog_sink(struct nulog *l, struct char_sink next);

/* nulog_read: up to cap bytes from off into dst; the count copied (0 at
 * the end). */
uint64_t nulog_read(const struct nulog *l, uint64_t off, char *dst, uint64_t cap);
#endif
