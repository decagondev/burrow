/* chacha.h - the ChaCha20 block function (RFC 8439 §2.3) and a generator
 * over it with fast key erasure, for the Go kernel's getrandom (W37-S01).
 * Pure: no CPU access, no locks; entropy.c gathers seeds and locks.
 * Docs: docs/04-plan/waves/WAVE-37-audit.md. */
#ifndef NUCLEUS_CHACHA_H
#define NUCLEUS_CHACHA_H
#include <stddef.h>
#include <stdint.h>

#define CHACHA_KEY_BYTES   32u
#define CHACHA_BLOCK_BYTES 64u

void chacha20_block(const uint8_t key[CHACHA_KEY_BYTES], uint32_t counter,
                    const uint8_t nonce[12], uint8_t out[CHACHA_BLOCK_BYTES]);

struct chacha_drbg { uint8_t key[CHACHA_KEY_BYTES]; };

/* Folds n bytes in: each 32-byte piece is XORed into the key, which is then
 * replaced by a block of itself, so the old key cannot be recovered. */
void chacha_drbg_mix(struct chacha_drbg *d, const uint8_t *in, size_t n);
/* Fills out; the key is replaced before any byte leaves. */
void chacha_drbg_read(struct chacha_drbg *d, uint8_t *out, size_t n);
#endif
