// intelports.go - the USB ports of Intel's 7 and 8 Series chipsets moved
// from EHCI to xHCI (BUG-0076), as Linux's usb_enable_intel_xhci_ports does.
//
// On Panther Point and Lynx Point (a ThinkCentre E73's H81: xHCI 8086:8c31)
// every port starts on the EHCI controllers, USB 3 ports' SuperSpeed lines
// off and their USB 2 lines routed to EHCI; until the OS writes the two
// switch registers in the xHCI's configuration space, a USB keyboard or a
// USB 2 stick never appears on the xHCI. Burrow drives no EHCI, so start
// switches every port the firmware allows (the PRM registers' masks).
// RULE: only the four Intel device IDs Linux switches; no other device's
// configuration space is written.
// Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0076).
package xhci

import "burrow/kernel/drivers/pci"

const (
	intelVendor  = 0x8086
	regUSB3PSSEN = 0xD8 // USB 3 SuperSpeed enable, one bit per port
	regUSB3PRM   = 0xDC // the ports the firmware lets the OS enable
	regXUSB2PR   = 0xD0 // USB 2 ports routed to the xHCI
	regUSB2PRM   = 0xD4 // the ports the firmware lets the OS route
)

// switchable are the xHCIs whose ports start on EHCI: Panther Point,
// Lynx Point, Lynx Point-LP and Wildcat Point-LP (Linux's list).
var switchable = map[uint16]bool{0x1E31: true, 0x8C31: true, 0x9C31: true, 0x9CB1: true}

// routeIntelPorts switches the ports to the xHCI and says which it got;
// false for any other controller.
func routeIntelPorts(cw pci.ConfigWriter, d pci.Device) (usb3, usb2 uint32, ok bool) {
	if d.Vendor != intelVendor || !switchable[d.ID] {
		return 0, 0, false
	}
	usb3 = cw.Read32(d.Bus, d.Dev, d.Fn, regUSB3PRM)
	cw.Write32(d.Bus, d.Dev, d.Fn, regUSB3PSSEN, usb3)
	usb2 = cw.Read32(d.Bus, d.Dev, d.Fn, regUSB2PRM)
	cw.Write32(d.Bus, d.Dev, d.Fn, regXUSB2PR, usb2)
	return cw.Read32(d.Bus, d.Dev, d.Fn, regUSB3PSSEN), cw.Read32(d.Bus, d.Dev, d.Fn, regXUSB2PR), true
}
