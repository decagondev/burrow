/* entropy.h - the nucleus's random generator for the Go kernel's
 * getrandom (W37-S01): seeded at boot from RDSEED, else RDRAND, with TSC
 * jitter always, and from RDRAND again at every request. Docs:
 * docs/04-plan/waves/WAVE-37-audit.md. */
#ifndef NUCLEUS_ENTROPY_H
#define NUCLEUS_ENTROPY_H
#include <stddef.h>
#include <stdint.h>

void entropy_init(void);                     /* prints "[nucleus] random: seeded from ..." */
void entropy_read(uint8_t *out, size_t n);   /* any context with a stack; never blocks */
#endif
