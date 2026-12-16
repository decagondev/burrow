/* test_edid.c - the monitor's preferred size from EDID
 * (loader/efi/edid.c, W51-S02): a good block of 1920x1080 and one of
 * 3840x2160 (the high nibbles), a wrong header, a wrong checksum, a short
 * block, a display descriptor first. */
#include <string.h>
#include "minitest.h"
#include "edid.h"

/* block: a base EDID block whose first descriptor is w x h, checksummed. */
static void block(uint8_t *b, uint32_t w, uint32_t h) {
    static const uint8_t hdr[8] = { 0x00, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0x00 };
    memset(b, 0, EDID_BLOCK_BYTES);
    memcpy(b, hdr, sizeof hdr);
    b[18] = 1, b[19] = 4;                       /* version 1.4 */
    uint8_t *d = b + 54;
    d[0] = 0x02, d[1] = 0x3A;                   /* 148.5 MHz */
    d[2] = (uint8_t)w, d[4] = (uint8_t)((w >> 8) << 4);
    d[5] = (uint8_t)h, d[7] = (uint8_t)((h >> 8) << 4);
    uint8_t sum = 0;
    for (int i = 0; i < EDID_BLOCK_BYTES - 1; i++) sum = (uint8_t)(sum + b[i]);
    b[EDID_BLOCK_BYTES - 1] = (uint8_t)(0x100 - sum);
}

TEST(edid_preferred_size) {
    uint8_t b[EDID_BLOCK_BYTES];
    uint32_t w = 0, h = 0;
    block(b, 1920, 1080);
    CHECK(edid_preferred(b, sizeof b, &w, &h) && w == 1920 && h == 1080);
    block(b, 3840, 2160);
    CHECK(edid_preferred(b, sizeof b, &w, &h) && w == 3840 && h == 2160);
    block(b, 1600, 900);
    CHECK(!edid_preferred(b, sizeof b - 1, &w, &h));    /* short */
    b[1] = 0;                                           /* a wrong header */
    CHECK(!edid_preferred(b, sizeof b, &w, &h));
    block(b, 1600, 900);
    b[100] ^= 1;                                        /* a wrong checksum */
    CHECK(!edid_preferred(b, sizeof b, &w, &h));
    block(b, 1600, 900);
    b[54] = b[55] = 0;                                  /* a display descriptor, not a timing */
    b[127] = (uint8_t)(b[127] + 0x02 + 0x3A);
    CHECK(!edid_preferred(b, sizeof b, &w, &h));
    CHECK(!edid_preferred(0, 0, &w, &h));
}
