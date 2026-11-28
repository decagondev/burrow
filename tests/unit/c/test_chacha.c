/* test_chacha.c - W37-S01: nucleus/chacha.c against RFC 8439's vectors,
 * and the generator's fast key erasure and mixing. */
#include "minitest.h"
#include "chacha.h"
#include <string.h>

static void key_0_to_31(uint8_t key[32]) {
    for (int i = 0; i < 32; i++) key[i] = (uint8_t)i;
}

/* RFC 8439 §2.3.2 */
TEST(chacha20_block_rfc8439) {
    uint8_t key[32], out[64];
    const uint8_t nonce[12] = { 0, 0, 0, 0x09, 0, 0, 0, 0x4a, 0, 0, 0, 0 };
    static const uint8_t want[64] = {
        0x10, 0xf1, 0xe7, 0xe4, 0xd1, 0x3b, 0x59, 0x15, 0x50, 0x0f, 0xdd, 0x1f, 0xa3, 0x20, 0x71, 0xc4,
        0xc7, 0xd1, 0xf4, 0xc7, 0x33, 0xc0, 0x68, 0x03, 0x04, 0x22, 0xaa, 0x9a, 0xc3, 0xd4, 0x6c, 0x4e,
        0xd2, 0x82, 0x64, 0x46, 0x07, 0x9f, 0xaa, 0x09, 0x14, 0xc2, 0xd7, 0x05, 0xd9, 0x8b, 0x02, 0xa2,
        0xb5, 0x12, 0x9c, 0xd1, 0xde, 0x16, 0x4e, 0xb9, 0xcb, 0xd0, 0x83, 0xe8, 0xa2, 0x50, 0x3c, 0x4e,
    };
    key_0_to_31(key);
    chacha20_block(key, 1, nonce, out);
    CHECK(memcmp(out, want, 64) == 0);
}

/* RFC 8439 §2.4.2's keystream, its first 16 bytes (counter 1) */
TEST(chacha20_keystream_rfc8439) {
    uint8_t key[32], out[64];
    const uint8_t nonce[12] = { 0, 0, 0, 0, 0, 0, 0, 0x4a, 0, 0, 0, 0 };
    const char *plain = "Ladies and Gentl";
    static const uint8_t cipher[16] = {
        0x6e, 0x2e, 0x35, 0x9a, 0x25, 0x68, 0xf9, 0x80, 0x41, 0xba, 0x07, 0x28, 0xdd, 0x0d, 0x69, 0x81,
    };
    key_0_to_31(key);
    chacha20_block(key, 1, nonce, out);
    for (int i = 0; i < 16; i++) CHECK((uint8_t)(plain[i] ^ out[i]) == cipher[i]);
}

TEST(chacha_drbg_erases_and_mixes) {
    struct chacha_drbg a, b;
    memset(&a, 0, sizeof a);
    memset(&b, 0, sizeof b);
    uint8_t x[300], y[300], before[32];
    memcpy(before, a.key, 32);
    chacha_drbg_read(&a, x, sizeof x);           /* more than one piece */
    CHECK(memcmp(before, a.key, 32) != 0);       /* the key moved on */
    chacha_drbg_read(&b, y, sizeof y);
    CHECK(memcmp(x, y, sizeof x) == 0);          /* the same seed, the same stream */
    chacha_drbg_read(&a, x, 64);
    CHECK(memcmp(x, y, 64) != 0);                /* never repeats itself */
    chacha_drbg_mix(&b, (const uint8_t *)"seed", 4);
    chacha_drbg_read(&a, x, 32);
    chacha_drbg_read(&b, y, 32);
    CHECK(memcmp(x, y, 32) != 0);                /* mixing changed the stream */
    uint8_t long_in[70] = { 1 };
    memcpy(before, b.key, 32);
    chacha_drbg_mix(&b, long_in, sizeof long_in); /* more than one key's worth */
    CHECK(memcmp(before, b.key, 32) != 0);
}
