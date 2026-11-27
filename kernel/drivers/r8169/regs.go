// Package r8169 drives Realtek's RTL8169/8168 family of gigabit Ethernet
// cards (W36-S04): the RTL8111/8168 on PCIe (PCI 10ec:8168, 10ec:8161),
// found on most desktop boards, among them the test bed's PCs, and the
// older RTL8169 on PCI (10ec:8169). Reset, the MAC address the firmware
// loaded into IDR0-5, one receive and one transmit ring of 16-byte
// descriptors that change hands by an ownership bit (no head or tail
// registers), in frames the nucleus hands out (PIT-44), the PHY's link
// switched on through the MII or, on the 8168G and later, the PHY's OCP
// window, and receive, transmit and link interrupts served as wake-ups
// (ADR-0005), on MSI where the card has it. Every card registers as the
// next netdev name (PIT-110). Never does a chip's own tuning (Linux's
// per-version ephy and ERI writes, firmware patches): it relies on what the
// firmware left, and the card's XID is logged so a failing chip can be
// named. Registers at their own width: ChipCmd and Cfg9346 are bytes,
// IntrStatus is a 16-bit write-1-to-clear register. Reference: the
// RTL8169 and RTL8111 datasheets, Linux's drivers/net/ethernet/realtek/
// r8169_main.c. Docs: docs/04-plan/waves/WAVE-36-bare-metal-speed.md.
package r8169

import (
	"sync/atomic"
	"unsafe"
)

const (
	Vendor = 0x10EC

	MMIOBytes = 0x100 // the register file

	regIDR0       = 0x00 // MAC address, 6 bytes
	regMAR0       = 0x08 // multicast hash, 8 bytes
	regTxDescLo   = 0x20
	regTxDescHi   = 0x24
	regChipCmd    = 0x37 // 8-bit
	regTxPoll     = 0x38 // 8-bit
	regIntrMask   = 0x3C // 16-bit
	regIntrStatus = 0x3E // 16-bit, write 1 to clear
	regTxConfig   = 0x40
	regRxConfig   = 0x44
	regCfg9346    = 0x50 // 8-bit: unlocks the configuration registers
	regPHYAR      = 0x60 // MII access
	regPHYStatus  = 0x6C // 8-bit
	regGPHYOCP    = 0xB8 // the PHY's OCP window (8168G and later)
	regRxMaxSize  = 0xDA // 16-bit
	regCPlusCmd   = 0xE0 // 16-bit
	regRxDescLo   = 0xE4
	regRxDescHi   = 0xE8
	regMaxTxSize  = 0xEC // 8-bit, in 128-byte units (PCIe chips)
	regMISC       = 0xF0 // PCIe chips

	cmdReset = 1 << 4
	cmdRxEnb = 1 << 3
	cmdTxEnb = 1 << 2

	txPollNPQ = 1 << 6 // the normal-priority queue has work

	cfgUnlock = 0xC0
	cfgLock   = 0x00

	rxAcceptMyPhys    = 1 << 1
	rxAcceptMulticast = 1 << 2
	rxAcceptBroadcast = 1 << 3
	rxDMAUnlimited    = 7 << 8
	rxFIFONone        = 7 << 13 // no FIFO threshold; RX128_INT_EN|RX_MULTI_EN on the 8168
	rxConfig          = rxFIFONone | rxDMAUnlimited | rxAcceptBroadcast | rxAcceptMulticast | rxAcceptMyPhys

	txDMAUnlimited = 7 << 8
	txIFG96        = 3 << 24
	txConfig       = txIFG96 | txDMAUnlimited
	xidShift       = 20
	xidMask        = 0xFCF // TxConfig's chip version, Linux's mask

	cpRxVLAN = 1 << 6

	miscRxDVGated = 1 << 19 // the 8168G and later hold receiving until it is cleared
	maxTxPackets  = 0x3F    // 8064 bytes, the non-jumbo setting

	phyLinkUp  = 1 << 1
	phyFull    = 1 << 0
	phy10      = 1 << 2
	phy100     = 1 << 3
	phy1000Ful = 1 << 4

	intRxOK          = 1 << 0
	intRxErr         = 1 << 1
	intTxOK          = 1 << 2
	intTxErr         = 1 << 3
	intRxDescUnavail = 1 << 4
	intLinkChg       = 1 << 5
	intRxFIFOOver    = 1 << 6
	intTxDescUnavail = 1 << 7
	intSysErr        = 1 << 15
	intRx            = intRxOK | intRxErr | intRxDescUnavail | intRxFIFOOver
	intTx            = intTxOK | intTxErr | intTxDescUnavail
	intWanted        = intRx | intTx | intLinkChg | intSysErr
)

// Model is what differs between the cards this driver knows.
type Model struct {
	Name   string
	Device uint16 // PCI device id (vendor 10ec)
	PCIe   bool   // MISC and MaxTxPacketSize exist; MSI is worth using
}

// Models are the cards this driver drives.
var Models = []Model{
	{Name: "RTL8111/8168", Device: 0x8168, PCIe: true},
	{Name: "RTL8111/8168 (8161)", Device: 0x8161, PCIe: true},
	{Name: "RTL8169", Device: 0x8169},
}

// ModelFor is the model with PCI device id dev.
func ModelFor(dev uint16) (Model, bool) {
	for _, m := range Models {
		if m.Device == dev {
			return m, true
		}
	}
	return Model{}, false
}

// Regs is the card's register file, each register at its own width.
type Regs interface {
	R8(off uint32) uint8
	R16(off uint32) uint16
	R32(off uint32) uint32
	W8(off uint32, v uint8)
	W16(off uint32, v uint16)
	W32(off uint32, v uint32)
}

// MMIO is Regs over the mapped BAR: every access one load or store of its
// width (the narrow ones calls the compiler cannot fold away or reorder;
// the 32-bit store is also a fence, as e1000's).
type MMIO []byte

func (m MMIO) R8(off uint32) uint8   { return load8((*uint8)(unsafe.Pointer(&m[off]))) }
func (m MMIO) R16(off uint32) uint16 { return load16((*uint16)(unsafe.Pointer(&m[off]))) }
func (m MMIO) R32(off uint32) uint32 { return atomic.LoadUint32((*uint32)(unsafe.Pointer(&m[off]))) }

func (m MMIO) W8(off uint32, v uint8)   { store8((*uint8)(unsafe.Pointer(&m[off])), v) }
func (m MMIO) W16(off uint32, v uint16) { store16((*uint16)(unsafe.Pointer(&m[off])), v) }
func (m MMIO) W32(off uint32, v uint32) {
	atomic.StoreUint32((*uint32)(unsafe.Pointer(&m[off])), v)
}

//go:noinline
func load8(p *uint8) uint8 { return *p }

//go:noinline
func load16(p *uint16) uint16 { return *p }

//go:noinline
func store8(p *uint8, v uint8) { *p = v }

//go:noinline
func store16(p *uint16, v uint16) { *p = v }
