package r8169

// phy.go - the PHY's registers and its link. Older chips reach the PHY's
// MII registers through PHYAR (flag set to write, set by the card when a
// read is ready); the 8168G and later through the PHY's OCP window
// (GPHY_OCP, the standard registers at 0xA400 + 2*reg, Linux's
// r8168g_mdio_read), where PHYAR may not answer. The driver asks both for
// the PHY's identifier and keeps the one that names Realtek, so no table
// of chip versions is needed. Starting the link only powers the PHY up and
// restarts autonegotiation when the firmware left it down; the link's
// state is read from PHYStatus, never from the PHY. Never waits longer
// than phyWait for one access.

import (
	"fmt"
	"time"
)

const (
	phyWait  = 10 * time.Millisecond
	phyFlag  = 1 << 31
	ocpBase  = 0xA400
	ocpShift = 15

	miiBMCR       = 0
	miiPHYID1     = 2
	miiPageSelect = 0x1F
	realtekPHYID1 = 0x001C

	bmcrANRestart = 1 << 9
	bmcrIsolate   = 1 << 10
	bmcrPowerDown = 1 << 11
	bmcrANEnable  = 1 << 12
)

// phyBus is one way to the PHY's registers.
type phyBus struct {
	name  string
	reg   uint32                // PHYAR or GPHY_OCP
	field func(r uint16) uint32 // where the register's address goes
}

var phyBuses = []phyBus{
	{"mii", regPHYAR, func(r uint16) uint32 { return uint32(r&0x1F) << 16 }},
	{"ocp", regGPHYOCP, func(r uint16) uint32 { return uint32(ocpBase+2*r) << ocpShift }},
}

// read is PHY register r over b, or false if the card never answered.
func (b *phyBus) read(regs Regs, r uint16) (uint16, bool) {
	regs.W32(b.reg, b.field(r))
	for start := time.Now(); time.Since(start) < phyWait; {
		if v := regs.R32(b.reg); v&phyFlag != 0 {
			return uint16(v), true
		}
	}
	return 0, false
}

// write sets PHY register r over b, false if the card never took it.
func (b *phyBus) write(regs Regs, r, v uint16) bool {
	regs.W32(b.reg, phyFlag|b.field(r)|uint32(v))
	for start := time.Now(); time.Since(start) < phyWait; {
		if regs.R32(b.reg)&phyFlag == 0 {
			return true
		}
	}
	return false
}

// findPHY is the bus whose PHY says it is Realtek's, or nil.
func findPHY(regs Regs) *phyBus {
	for i := range phyBuses {
		if id, ok := phyBuses[i].read(regs, miiPHYID1); ok && id == realtekPHYID1 {
			return &phyBuses[i]
		}
	}
	return nil
}

// startLink powers the PHY up and restarts autonegotiation if the
// firmware left it powered down, isolated or not negotiating.
func startLink(regs Regs, b *phyBus) error {
	if b.name == "mii" && !b.write(regs, miiPageSelect, 0) {
		return fmt.Errorf("phy: page select not taken")
	}
	bmcr, ok := b.read(regs, miiBMCR)
	if !ok {
		return fmt.Errorf("phy: BMCR not read")
	}
	if bmcr&(bmcrPowerDown|bmcrIsolate) == 0 && bmcr&bmcrANEnable != 0 {
		return nil
	}
	if !b.write(regs, miiBMCR, bmcrANEnable|bmcrANRestart) {
		return fmt.Errorf("phy: BMCR not taken")
	}
	return nil
}

// linkString is PHYStatus in words.
func linkString(st uint8) string {
	if st&phyLinkUp == 0 {
		return "down"
	}
	speed := "10"
	switch {
	case st&phy1000Ful != 0:
		return "up, 1000 Mb/s full duplex"
	case st&phy100 != 0:
		speed = "100"
	}
	duplex := "half"
	if st&phyFull != 0 {
		duplex = "full"
	}
	return "up, " + speed + " Mb/s " + duplex + " duplex"
}
