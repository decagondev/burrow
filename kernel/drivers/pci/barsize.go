// barsize.go - how big a memory BAR is (BUG-0075): the standard probe, as
// Linux's pci_read_bases does: memory and I/O decode off, all ones written
// to the BAR (and its high half for a 64-bit one), the size mask read back,
// the BAR and the command register restored.
//
// A driver maps what its registers need; the xHCI driver now maps its whole
// BAR, since a controller's extended capabilities may sit far past the
// registers (an Intel 8 Series xHCI's firmware hand-off at 0x8000).
// RULE: never leaves a BAR or the command register changed.
// Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0075).
package pci

// MemSize is memory BAR i's size in bytes; 0 for an I/O BAR or one that
// decodes nothing.
func MemSize(cw ConfigWriter, d Device, i int) uint64 {
	off := uint8(offBAR0 + 4*i)
	lo := cw.Read32(d.Bus, d.Dev, d.Fn, off)
	if lo&1 != 0 {
		return 0
	}
	is64 := (lo>>1)&3 == 2 && i+1 < len(d.BAR)
	cmd := cw.Read32(d.Bus, d.Dev, d.Fn, offCommand) & 0xFFFF
	cw.Write32(d.Bus, d.Dev, d.Fn, offCommand, cmd&^(cmdMemory|cmdIO))
	cw.Write32(d.Bus, d.Dev, d.Fn, off, 0xFFFFFFFF)
	maskLo := cw.Read32(d.Bus, d.Dev, d.Fn, off)
	cw.Write32(d.Bus, d.Dev, d.Fn, off, lo)
	maskHi := uint32(0xFFFFFFFF)
	if is64 {
		hi := cw.Read32(d.Bus, d.Dev, d.Fn, off+4)
		cw.Write32(d.Bus, d.Dev, d.Fn, off+4, 0xFFFFFFFF)
		maskHi = cw.Read32(d.Bus, d.Dev, d.Fn, off+4)
		cw.Write32(d.Bus, d.Dev, d.Fn, off+4, hi)
	}
	cw.Write32(d.Bus, d.Dev, d.Fn, offCommand, cmd)
	mask := uint64(maskHi)<<32 | uint64(maskLo&^0xF)
	if maskLo&^0xF == 0 && !is64 {
		return 0
	}
	return mask & -mask // the lowest bit that stays set is the size
}
