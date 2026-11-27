package r8169

// fakeCard plays an RTL8111/8168 for host tests: a byte-wide register file
// with ChipCmd's reset, IntrStatus's write-1-to-clear, TxConfig's
// read-only XID, a PHY behind PHYAR or behind the OCP window (or neither)
// that starts powered down and comes up when autonegotiation restarts, and
// rings walked by their own bits from the descriptor addresses, wrapping
// at RingEnd. Its DMA pages sit above 4 GiB, so both address halves
// matter. It raises its interrupt like the real card.

import (
	"encoding/binary"
	"sync"
	"sync/atomic"
	"unsafe"

	"burrow/kernel/haltest"
)

type fakeMem struct {
	mu    sync.Mutex
	pages map[uint64][]byte
	next  uint64
}

func newFakeMem() *fakeMem { return &fakeMem{pages: map[uint64][]byte{}, next: 0x1_2345_0000} }

func (m *fakeMem) page() (uint64, []byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	pa := m.next
	m.next += PageBytes
	m.pages[pa] = make([]byte, PageBytes)
	return pa, m.pages[pa], nil
}

func (m *fakeMem) at(pa uint64, n int) []byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	base := pa &^ (PageBytes - 1)
	return m.pages[base][pa-base : pa-base+uint64(n)]
}

type fakeCard struct {
	mu      sync.Mutex
	reg     [MMIOBytes]byte
	phyBus  string // "mii", "ocp" or "" (no PHY answers)
	phy     map[uint16]uint16
	mem     *fakeMem
	irq     *haltest.FakeIRQ
	txHead  uint32
	rxHead  uint32
	sent    [][]byte
	stalled bool // the transmitter does not move (a full ring)
	locked  bool // a descriptor address was written with Cfg9346 locked
}

const fakeXID = 0x541 // an RTL8168H

func newFakeCard(phyBus string) *fakeCard {
	c := &fakeCard{
		phyBus: phyBus,
		phy:    map[uint16]uint16{miiPHYID1: realtekPHYID1, miiBMCR: bmcrPowerDown},
		mem:    newFakeMem(),
		irq:    haltest.NewFakeIRQ(),
	}
	copy(c.reg[regIDR0:], []byte{0x00, 0xE0, 0x4C, 0x68, 0x00, 0x01})
	c.put32(regTxConfig, fakeXID<<xidShift)
	c.put32(regMISC, miscRxDVGated)
	c.put16(regCPlusCmd, cpRxVLAN)
	return c
}

func (c *fakeCard) get16(off uint32) uint16    { return binary.LittleEndian.Uint16(c.reg[off:]) }
func (c *fakeCard) get32(off uint32) uint32    { return binary.LittleEndian.Uint32(c.reg[off:]) }
func (c *fakeCard) put16(off uint32, v uint16) { binary.LittleEndian.PutUint16(c.reg[off:], v) }
func (c *fakeCard) put32(off uint32, v uint32) { binary.LittleEndian.PutUint32(c.reg[off:], v) }

func (c *fakeCard) R8(off uint32) uint8 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reg[off]
}

func (c *fakeCard) R16(off uint32) uint16 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.get16(off)
}

func (c *fakeCard) R32(off uint32) uint32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.get32(off)
}

func (c *fakeCard) W8(off uint32, v uint8) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case off == regChipCmd && v&cmdReset != 0:
		c.reg[regChipCmd] = 0 // the reset is over at once
		c.put16(regIntrMask, 0)
		c.put16(regIntrStatus, 0)
		c.txHead, c.rxHead = 0, 0
	case off == regTxPoll:
		if v&txPollNPQ != 0 && !c.stalled {
			c.transmit()
		}
	default:
		c.reg[off] = v
	}
}

func (c *fakeCard) W16(off uint32, v uint16) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if off == regIntrStatus {
		c.put16(off, c.get16(off)&^v)
		return
	}
	c.put16(off, v)
}

func (c *fakeCard) W32(off uint32, v uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch off {
	case regTxConfig:
		v = v&^(xidMask<<xidShift) | fakeXID<<xidShift
	case regTxDescLo, regTxDescHi, regRxDescLo, regRxDescHi:
		if c.reg[regCfg9346] != cfgUnlock {
			c.locked = true
		}
	case regPHYAR:
		if c.phyBus == "mii" {
			v = c.phyAccess(v, uint16(v>>16)&0x1F)
		}
	case regGPHYOCP:
		if addr := uint16(v >> ocpShift); c.phyBus == "ocp" && addr >= ocpBase && addr < ocpBase+64 {
			v = c.phyAccess(v, (addr-ocpBase)/2)
		}
	}
	c.put32(off, v)
}

// phyAccess serves a PHY access request v for register r: a write clears
// the flag when taken, a read sets it with the value.
func (c *fakeCard) phyAccess(v uint32, r uint16) uint32 {
	if v&phyFlag == 0 {
		return v | phyFlag | uint32(c.phy[r])
	}
	c.phy[r] = uint16(v)
	if r == miiBMCR && uint16(v)&bmcrANRestart != 0 {
		c.phy[r] = uint16(v) &^ bmcrANRestart
		c.reg[regPHYStatus] = phyLinkUp | phy1000Ful | phyFull
		c.raise(intLinkChg)
	}
	return v &^ phyFlag
}

func (c *fakeCard) desc(lo uint32, i uint32) []byte {
	pa := uint64(c.get32(lo)) | uint64(c.get32(lo+4))<<32
	return c.mem.at(pa+uint64(i*descBytes), descBytes)
}

func opts(d []byte) *uint32 { return (*uint32)(unsafe.Pointer(&d[0])) }

// transmit sends every descriptor the driver owns over, from the head on.
func (c *fakeCard) transmit() {
	for {
		d := c.desc(regTxDescLo, c.txHead)
		o := atomic.LoadUint32(opts(d))
		if o&descOwn == 0 || c.reg[regChipCmd]&cmdTxEnb == 0 {
			break
		}
		n := int(o & descLen)
		c.sent = append(c.sent, append([]byte(nil), c.mem.at(binary.LittleEndian.Uint64(d[8:]), n)...))
		atomic.StoreUint32(opts(d), o&^descOwn)
		c.txHead = advance(c.txHead, o)
	}
	c.raise(intTxOK)
}

func advance(i, o uint32) uint32 {
	if o&descEnd != 0 {
		return 0
	}
	return i + 1
}

func (c *fakeCard) unstall() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stalled = false
	c.transmit()
}

// deliver receives frame (and a CRC) into the descriptor at the head, marked
// with an error if bad; false is a ring with no descriptor left.
func (c *fakeCard) deliver(frame []byte, bad bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	d := c.desc(regRxDescLo, c.rxHead)
	o := atomic.LoadUint32(opts(d))
	if c.reg[regChipCmd]&cmdRxEnb == 0 || o&descOwn == 0 || int(o&descLen) < len(frame)+crcBytes {
		c.raise(intRxDescUnavail)
		return false
	}
	n := copy(c.mem.at(binary.LittleEndian.Uint64(d[8:]), len(frame)+crcBytes), append(frame, 0xC0, 0xC1, 0xC2, 0xC3))
	st := uint32(descFirst | descLast | n)
	if bad {
		st |= rxError
	}
	atomic.StoreUint32(opts(d), st)
	c.rxHead = advance(c.rxHead, o)
	c.raise(intRxOK)
	return true
}

func (c *fakeCard) raise(cause uint16) {
	c.put16(regIntrStatus, c.get16(regIntrStatus)|cause)
	if c.get16(regIntrMask)&cause != 0 {
		c.irq.Fire()
	}
}

func (c *fakeCard) sentFrames() [][]byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([][]byte(nil), c.sent...)
}
