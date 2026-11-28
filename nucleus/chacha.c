/* chacha.c - ChaCha20 (RFC 8439 §2.3) and a fast-key-erasure generator
 * (W37-S01). Pure: host-tested against RFC 8439's vectors in
 * tests/unit/c/test_chacha.c. It never gathers entropy (entropy.c does).
 * Docs: docs/04-plan/waves/WAVE-37-audit.md. */
#include "chacha.h"
#include "lib_string.h"

#define CHUNK_BYTES 256u                /* output per key before it is replaced */
#define MIX_COUNTER 0xFFFFFFFFu         /* the block mixing uses: never one read() uses */

static uint32_t rotl(uint32_t x, int n) { return x << n | x >> (32 - n); }
static uint32_t le32(const uint8_t *p) {
    return (uint32_t)p[0] | (uint32_t)p[1] << 8 | (uint32_t)p[2] << 16 | (uint32_t)p[3] << 24;
}

#define QR(a, b, c, d) \
    x[a] += x[b]; x[d] = rotl(x[d] ^ x[a], 16); \
    x[c] += x[d]; x[b] = rotl(x[b] ^ x[c], 12); \
    x[a] += x[b]; x[d] = rotl(x[d] ^ x[a], 8);  \
    x[c] += x[d]; x[b] = rotl(x[b] ^ x[c], 7)

void chacha20_block(const uint8_t key[CHACHA_KEY_BYTES], uint32_t counter,
                    const uint8_t nonce[12], uint8_t out[CHACHA_BLOCK_BYTES]) {
    uint32_t s[16] = { 0x61707865u, 0x3320646eu, 0x79622d32u, 0x6b206574u }, x[16];
    for (int i = 0; i < 8; i++) s[4 + i] = le32(key + 4 * i);
    s[12] = counter;
    for (int i = 0; i < 3; i++) s[13 + i] = le32(nonce + 4 * i);
    for (int i = 0; i < 16; i++) x[i] = s[i];
    for (int i = 0; i < 10; i++) {
        QR(0, 4, 8, 12); QR(1, 5, 9, 13); QR(2, 6, 10, 14); QR(3, 7, 11, 15);
        QR(0, 5, 10, 15); QR(1, 6, 11, 12); QR(2, 7, 8, 13); QR(3, 4, 9, 14);
    }
    for (int i = 0; i < 16; i++) {
        uint32_t v = x[i] + s[i];
        out[4 * i] = (uint8_t)v; out[4 * i + 1] = (uint8_t)(v >> 8);
        out[4 * i + 2] = (uint8_t)(v >> 16); out[4 * i + 3] = (uint8_t)(v >> 24);
    }
}

static const uint8_t g_zero_nonce[12];

/* Through a volatile pointer, so the compiler keeps the stores. */
static void wipe(void *p, size_t n) {
    volatile uint8_t *v = p;
    while (n--) *v++ = 0;
}

void chacha_drbg_mix(struct chacha_drbg *d, const uint8_t *in, size_t n) {
    uint8_t blk[CHACHA_BLOCK_BYTES];
    do {
        size_t take = n < CHACHA_KEY_BYTES ? n : CHACHA_KEY_BYTES;
        for (size_t i = 0; i < take; i++) d->key[i] ^= in[i];
        chacha20_block(d->key, MIX_COUNTER, g_zero_nonce, blk);
        memcpy(d->key, blk, CHACHA_KEY_BYTES);
        in += take;
        n -= take;
    } while (n > 0);
    wipe(blk, sizeof blk);
}

void chacha_drbg_read(struct chacha_drbg *d, uint8_t *out, size_t n) {
    uint8_t buf[CHACHA_KEY_BYTES + CHUNK_BYTES + CHACHA_BLOCK_BYTES];
    while (n > 0) {
        size_t take = n < CHUNK_BYTES ? n : CHUNK_BYTES;
        size_t want = CHACHA_KEY_BYTES + take;
        uint32_t c = 0;
        for (size_t i = 0; i < want; i += CHACHA_BLOCK_BYTES) chacha20_block(d->key, c++, g_zero_nonce, buf + i);
        memcpy(d->key, buf, CHACHA_KEY_BYTES);
        memcpy(out, buf + CHACHA_KEY_BYTES, take);
        out += take;
        n -= take;
    }
    wipe(buf, sizeof buf);
}
