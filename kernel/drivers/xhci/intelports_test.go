package xhci

import (
	"testing"

	"burrow/kernel/drivers/pci"
)

type cfgWords map[uint8]uint32

func (c cfgWords) Read32(_, _, _, off uint8) uint32     { return c[off] }
func (c cfgWords) Write32(_, _, _, off uint8, v uint32) { c[off] = v }

// BUG-0076: a ThinkCentre E73's H81 xHCI (8086:8c31) starts with every port
// on EHCI; the PRM masks say which may move, and they all must.
func TestBug0076IntelPortsMoveToXHCI(t *testing.T) {
	c := cfgWords{regUSB3PRM: 0x3, regUSB2PRM: 0x3FFF}
	usb3, usb2, ok := routeIntelPorts(c, pci.Device{Vendor: intelVendor, ID: 0x8C31})
	if !ok || usb3 != 0x3 || usb2 != 0x3FFF || c[regUSB3PSSEN] != 0x3 || c[regXUSB2PR] != 0x3FFF {
		t.Fatalf("ok %v usb3 %#x usb2 %#x", ok, usb3, usb2)
	}
	other := cfgWords{regUSB3PRM: 0xF, regUSB2PRM: 0xF}
	if _, _, ok := routeIntelPorts(other, pci.Device{Vendor: 0x1B36, ID: 0x000D}); ok || len(other) != 2 {
		t.Fatal("QEMU's xHCI had its configuration space written")
	}
}
