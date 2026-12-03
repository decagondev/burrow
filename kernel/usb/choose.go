// choose.go picks the configuration a device is set to (W42-S01), the way
// Linux's usb_choose_configuration does: a device may offer several (QEMU's
// usb-net and many USB Ethernet adapters offer RNDIS and a standard CDC
// configuration side by side), and the one whose first interface is a
// standard class wins over RNDIS, and RNDIS over a vendor's own class;
// among equals the first offered. Kargs usbnet=rndis (SetPreferRNDIS)
// turns the first two round, so a test reaches both drivers on one device.
// Pure: never talks to a device. Docs:
// docs/04-plan/waves/WAVE-42-usb-tethering.md (S01).
package usb

import (
	"fmt"
	"strings"
	"sync/atomic"
)

// Interface codes Linux's chooser and the network drivers look at (CDC
// 1.2 §4.2-4.4; Linux's rndis_host matches the RNDIS triples).
const (
	ClassComm     = 0x02
	ClassCDCData  = 0x0A
	ClassWireless = 0xE0
	ClassMisc     = 0xEF
	ClassVendor   = 0xFF

	subclassECM = 0x06
	subclassNCM = 0x0D
	subclassACM = 0x02
)

// Ranks, best first.
const (
	rankStandard = iota
	rankRNDIS
	rankVendor
	rankEmpty
)

var preferRNDIS atomic.Bool

// SetPreferRNDIS makes Choose rank RNDIS above the standard classes
// (kargs usbnet=rndis).
func SetPreferRNDIS(on bool) { preferRNDIS.Store(on) }

// IsRNDIS says the interface is RNDIS's control interface.
func IsRNDIS(ifc Interface) bool {
	switch {
	case ifc.Class == ClassWireless && ifc.SubClass == 0x01 && ifc.Protocol == 0x03:
		return true
	case ifc.Class == ClassComm && ifc.SubClass == subclassACM && ifc.Protocol == 0xFF:
		return true
	case ifc.Class == ClassMisc && ifc.SubClass == 0x04 && ifc.Protocol == 0x01:
		return true
	}
	return false
}

func rank(c Config) int {
	if len(c.Interfaces) == 0 {
		return rankEmpty
	}
	first := c.Interfaces[0]
	r := rankStandard
	switch {
	case IsRNDIS(first):
		r = rankRNDIS
	case first.Class == ClassVendor:
		r = rankVendor
	}
	if preferRNDIS.Load() && r <= rankRNDIS {
		r = rankRNDIS - r // standard and RNDIS change places
	}
	return r
}

// Choose is the index of the configuration to set.
func Choose(cfgs []Config) int {
	best := 0
	for i, c := range cfgs {
		if rank(c) < rank(cfgs[best]) {
			best = i
		}
	}
	return best
}

// ConfigSummary is "config V: C.S.P, C.S.P" for the report's lines.
func ConfigSummary(c Config) string {
	var ifs []string
	for _, ifc := range c.Interfaces {
		ifs = append(ifs, fmt.Sprintf("%02x.%02x.%02x", ifc.Class, ifc.SubClass, ifc.Protocol))
	}
	return fmt.Sprintf("config %d: %s", c.Value, strings.Join(ifs, ", "))
}
