/* edid.h - the monitor's own size (W51-S02, E32.F03): the preferred
 * timing's active pixels from an EDID block that GOP's EDID protocols
 * hand over (gop.c then sets the GOP mode of that size, if listed). Pure: no
 * firmware calls (gop.c makes them), host-tested in tests/unit/c/test_edid.c.
 * Never trusts a block that fails its header or checksum. VESA E-EDID 1.4,
 * 3.10; UEFI 2.10, 12.9.3. Docs: docs/04-plan/waves/WAVE-51-quality-of-life.md. */
#ifndef BURROW_EFI_EDID_H
#define BURROW_EFI_EDID_H
#include <stdint.h>

#define EDID_BLOCK_BYTES 128

/* edid_preferred: the first detailed timing's active width and height from
 * a base block; 0 if the block is short, its header or checksum is wrong,
 * or its first descriptor is not a timing. */
int edid_preferred(const uint8_t *edid, uint32_t size_bytes, uint32_t *width, uint32_t *height);
#endif
