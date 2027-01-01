// clock.go keeps the clock of the codecs' link on while the controller is
// reset (BUG-0349). From Skylake on, Intel's controllers stop it by
// themselves when they find it idle (MISCBDCGE in their configuration
// space), also just after a reset, and a codec without a clock takes no
// command: it answers nothing, or zeroes. Linux holds it the same way
// (hda_intel_init_chip). These controllers are told by their list of links,
// which older ones do not have. Never leaves the clock held.
// Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0349).
package hda

import "burrow/kernel/drivers/pci"

const (
	regLLCH    = 0x14 // 16: where the list of capabilities begins, 0 without one
	capIDShift = 16   // a capability: its number in 27:16, the next one's place in 15:0
	capIDMask  = 0xFFF
	capLinks   = 2 // the links behind this controller, each with a power switch
	mostCaps   = 16

	regCGCTL  = 0x48   // configuration space
	miscBDCGE = 1 << 6 // the link's clock may stop
)

// hasLinks says whether the controller lists its links.
func hasLinks(r Regs) bool {
	at := uint32(r.R16(regLLCH))
	for i := 0; i < mostCaps && at != 0 && at+4 <= mmioBytes; i++ {
		v := r.R32(at)
		if v>>capIDShift&capIDMask == capLinks {
			return true
		}
		at = v & 0xFFFF
	}
	return false
}

// holdClock keeps the link's clock on until what it returns is called.
func holdClock(cfg pci.ConfigWriter, d pci.Device, r Regs) (release func()) {
	if d.Vendor != intelVendor || !hasLinks(r) {
		return func() {}
	}
	was := cfg.Read32(d.Bus, d.Dev, d.Fn, regCGCTL)
	cfg.Write32(d.Bus, d.Dev, d.Fn, regCGCTL, was&^miscBDCGE)
	return func() { cfg.Write32(d.Bus, d.Dev, d.Fn, regCGCTL, was) }
}
