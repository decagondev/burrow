package r8169

// r8169.go - a started card: reset, the address, the rings, the PHY, the
// interrupt and the netdev.Device methods. The start follows Linux's
// rtl_hw_start order (descriptor addresses with the configuration
// unlocked, then the transmitter and receiver switched on, then their
// configuration, then interrupts), which the RTL8169 needs.

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"burrow/kernel/netdev"
)

const (
	MTU       = 1500
	maxFrame  = MTU + 14 // the CRC is the card's
	resetWait = 100 * time.Millisecond
)

// NIC is a started card; it is a netdev.Device.
type NIC struct {
	regs  Regs
	model Model
	xid   uint32
	mac   netdev.MAC
	phy   string // the PHY bus found: "mii", "ocp" or "none"
	rx    *ring

	txMu sync.Mutex // Send may come from any goroutine
	tx   *ring

	mu    sync.Mutex
	recv  func([]byte)
	stats netdev.Stats
}

// New resets the card behind regs (a model's), reads its address, sets up
// both rings in pages from page, starts the PHY's link and turns
// receiving, sending and interrupts on. The caller serves the interrupt
// with Interrupt.
func New(regs Regs, page DMAPage, model Model) (*NIC, error) {
	n := &NIC{regs: regs, model: model, phy: "none"}
	n.xid = regs.R32(regTxConfig) >> xidShift & xidMask
	if err := n.reset(); err != nil {
		return nil, err
	}
	for i := range n.mac {
		n.mac[i] = regs.R8(regIDR0 + uint32(i))
	}
	var err error
	if n.rx, err = newRing(page); err != nil {
		return nil, err
	}
	if n.tx, err = newRing(page); err != nil {
		return nil, err
	}
	n.rx.armRX()
	n.startRings()
	if b := findPHY(regs); b != nil {
		n.phy = b.name
		if err := startLink(regs, b); err != nil {
			return nil, err
		}
	}
	regs.W16(regIntrStatus, 0xFFFF) // causes from the start (the PHY's link) are stale
	regs.W16(regIntrMask, intWanted)
	return n, nil
}

func (n *NIC) reset() error {
	r := n.regs
	r.W16(regIntrMask, 0)
	r.W16(regIntrStatus, 0xFFFF)
	r.W8(regChipCmd, cmdReset)
	for start := time.Now(); r.R8(regChipCmd)&cmdReset != 0; time.Sleep(time.Millisecond) {
		if time.Since(start) > resetWait {
			return errors.New("the card did not come out of reset")
		}
	}
	if n.model.PCIe {
		r.W32(regMISC, r.R32(regMISC)&^miscRxDVGated)
	}
	return nil
}

func (n *NIC) startRings() {
	r := n.regs
	r.W8(regCfg9346, cfgUnlock)
	r.W16(regRxMaxSize, bufBytes)
	r.W16(regCPlusCmd, r.R16(regCPlusCmd)&^cpRxVLAN)
	if n.model.PCIe {
		r.W8(regMaxTxSize, maxTxPackets)
	}
	r.W32(regTxDescHi, uint32(n.tx.descPA>>32)) // the high halves first, as Linux
	r.W32(regTxDescLo, uint32(n.tx.descPA))
	r.W32(regRxDescHi, uint32(n.rx.descPA>>32))
	r.W32(regRxDescLo, uint32(n.rx.descPA))
	r.W8(regCfg9346, cfgLock)
	r.W8(regChipCmd, cmdTxEnb|cmdRxEnb)
	r.W32(regRxConfig, rxConfig)
	r.W32(regTxConfig, txConfig)
	r.W32(regMAR0+4, ^uint32(0)) // every multicast group: IPv6's neighbours
	r.W32(regMAR0, ^uint32(0))
}

// Interrupt serves the card and reports whether it raised the interrupt:
// a status of 0 is another device's on a shared line, all ones a card
// that is gone. The causes are cleared before the rings are read, so a
// frame that lands meanwhile raises the interrupt again.
func (n *NIC) Interrupt() (mine bool) {
	cause := n.regs.R16(regIntrStatus)
	if cause == 0 || cause == 0xFFFF {
		return false
	}
	n.regs.W16(regIntrStatus, cause)
	if cause&intRx != 0 {
		n.drainRX()
	}
	if cause&intTx != 0 {
		n.txMu.Lock()
		n.tx.reclaim()
		n.txMu.Unlock()
	}
	return true
}

func (n *NIC) drainRX() {
	for {
		frame, done := n.rx.received()
		if !done {
			return
		}
		n.mu.Lock()
		recv := n.recv
		if frame == nil || recv == nil {
			n.stats.RxDropped++
		} else {
			n.stats.RxFrames++
			n.stats.RxBytes += uint64(len(frame))
		}
		n.mu.Unlock()
		if frame != nil && recv != nil {
			recv(frame)
		}
	}
}

func (n *NIC) Send(frame []byte) error {
	if len(frame) > maxFrame {
		return fmt.Errorf("r8169: a %d-byte frame is over %d", len(frame), maxFrame)
	}
	n.txMu.Lock()
	ok := n.tx.queue(frame)
	if ok {
		n.regs.W8(regTxPoll, txPollNPQ)
	}
	n.txMu.Unlock()
	n.mu.Lock()
	defer n.mu.Unlock()
	if !ok {
		n.stats.TxBusy++
		return netdev.ErrBusy
	}
	n.stats.TxFrames++
	n.stats.TxBytes += uint64(len(frame))
	return nil
}

func (n *NIC) SetReceiver(f func([]byte)) {
	n.mu.Lock()
	n.recv = f
	n.mu.Unlock()
}

func (n *NIC) Stats() netdev.Stats {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.stats
}

func (n *NIC) MAC() netdev.MAC { return n.mac }
func (n *NIC) Model() Model    { return n.model }
func (n *NIC) MTU() int        { return MTU }
func (n *NIC) Driver() string  { return "r8169" }
func (n *NIC) XID() uint32     { return n.xid }
func (n *NIC) PHY() string     { return n.phy }
func (n *NIC) LinkUp() bool    { return n.regs.R8(regPHYStatus)&phyLinkUp != 0 }
func (n *NIC) Link() string    { return linkString(n.regs.R8(regPHYStatus)) }
