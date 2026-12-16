/* edid.c - see edid.h. Pure: reads the bytes and modes it is given; no
 * firmware calls, no globals. */
#include "edid.h"

static const uint8_t edid_header[8] = { 0x00, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0x00 };

#define EDID_DTD0       54  /* the first 18-byte descriptor: the preferred timing */

int edid_preferred(const uint8_t *edid, uint32_t size_bytes, uint32_t *width, uint32_t *height) {
    if (!edid || size_bytes < EDID_BLOCK_BYTES) return 0;
    uint8_t sum = 0;
    for (uint32_t i = 0; i < EDID_BLOCK_BYTES; i++) {
        if (i < sizeof edid_header && edid[i] != edid_header[i]) return 0;
        sum = (uint8_t)(sum + edid[i]);
    }
    if (sum != 0) return 0;
    const uint8_t *d = edid + EDID_DTD0;
    if (d[0] == 0 && d[1] == 0) return 0;      /* a pixel clock of 0: a display descriptor */
    uint32_t w = d[2] | (uint32_t)(d[4] & 0xF0) << 4;
    uint32_t h = d[5] | (uint32_t)(d[7] & 0xF0) << 4;
    if (w == 0 || h == 0) return 0;
    *width = w, *height = h;
    return 1;
}
