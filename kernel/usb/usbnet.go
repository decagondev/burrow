// usbnet.go is a USB network card (W42-S01): a data interface's bulk IN
// and OUT pipes and, when the device has one, its interrupt endpoint's
// notifications, served as a netdev.Device under the next free ethN. How
// frames are packed into transfers is a framing's (CDC-ECM's one frame
// per transfer; RNDIS's headers, several frames to a transfer, since
// W42-S03; NCM's blocks of several frames since S04, gathered from what
// is queued when the sender wakes, never held back for a timer). Frames
// to send are copied into a queue a goroutine of the card's own sends
// from, so Send never blocks;
// a goroutine reads the IN pipe with no time limit (Patient) and hands
// each frame to the receiver. A stalled endpoint is cleared and the card
// goes on; any other error means the device is gone: the card's link goes
// down and its goroutines end, never a panic. Never touches a controller.
// Docs: docs/04-plan/waves/WAVE-42-usb-tethering.md (S01).
package usb

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"burrow/kernel/driver"
	"burrow/kernel/netdev"
)

// framing packs frames into transfers and unpacks them.
type framing interface {
	// rxBytes is the size of one IN transfer.
	rxBytes() int
	// unwrap calls each with every frame one IN transfer carries.
	unwrap(b []byte, each func(frame []byte)) error
	// wrap is the OUT transfer that carries frame.
	wrap(frame []byte) []byte
}

// gatherer is a framing that packs several frames into one OUT transfer
// (NCM): gather takes frames from the front of q and returns the
// transfer and how many it took, at least one (nil: the first never fits
// and is dropped).
type gatherer interface {
	gather(q [][]byte) (block []byte, took int)
}

const gatherFrames = 32 // frames taken from the queue for one gather

// rxQueue is how many IN transfers a pipe that can keep several queued
// (ReadAhead) keeps waiting for the device (W42-S07; Linux's usbnet keeps
// up to 60 on a high-speed device).
const rxQueue = 8

// txInFlight is how many OUT transfers a pipe that can keep several in
// flight (WriteBehind) is given (W42-S07).
const txInFlight = 8

const (
	txQueueFrames  = 64 // frames waiting to be sent
	ethHeaderBytes = 14
	ethMTU         = 1500
	maxStalls      = 16 // stalls in a row before the card gives up
	notifyBytes    = 16

	cdcNotifyType       = 0xA1 // class, interface, device to host
	cdcNetworkConnected = 0x00
	cdcSpeedChange      = 0x2A
)

// Card is one USB network card.
type Card struct {
	Kind   string // "cdc-ecm", "rndis", "cdc-ncm"
	d      Device
	f      framing
	in     Pipe
	out    Pipe
	inEP   Endpoint
	outEP  Endpoint
	notify Pipe // nil when the device has no notifications
	mac    netdev.MAC
	mtu    int
	warn   func(string, ...any)
	onNote func([]byte) // a framing's own notifications (RNDIS); nil: CDC's

	link atomic.Bool
	recv atomic.Pointer[func([]byte)]
	tx   chan []byte
	gone chan struct{}
	once sync.Once

	rxFrames, rxBytesN, rxDropped atomic.Uint64
	txFrames, txBytesN, txBusy    atomic.Uint64
}

// errCardGone is Send's answer once the device has gone.
var errCardGone = errors.New("usb net: device gone")

// newCard opens the data pipes (and the notification pipe, if any) and
// starts the card's goroutines.
func newCard(kind string, d Device, f framing, in, out Endpoint, notify *Endpoint,
	mac netdev.MAC, mtu int, warn func(string, ...any)) (*Card, error) {
	c, err := openCard(kind, d, f, in, out, notify, mac, mtu, warn)
	if err != nil {
		return nil, err
	}
	c.start()
	return c, nil
}

// openCard opens the card's pipes; start starts its goroutines.
func openCard(kind string, d Device, f framing, in, out Endpoint, notify *Endpoint,
	mac netdev.MAC, mtu int, warn func(string, ...any)) (*Card, error) {
	c := &Card{Kind: kind, d: d, f: f, inEP: in, outEP: out, mac: mac, mtu: mtu, warn: warn,
		tx: make(chan []byte, txQueueFrames), gone: make(chan struct{})}
	var err error
	if c.in, err = d.Open(in); err != nil {
		return nil, fmt.Errorf("bulk in: %w", err)
	}
	if c.out, err = d.Open(out); err != nil {
		return nil, fmt.Errorf("bulk out: %w", err)
	}
	if p, ok := c.in.(Patient); ok {
		p.WaitForever()
	}
	if r, ok := c.in.(ReadAhead); ok { // W42-S07: never a frame waiting for the driver's round trip
		if err := r.ReadAhead(rxQueue, f.rxBytes()); err != nil {
			warn("%s: bulk in: one transfer at a time: %v", kind, err)
		}
	}
	if w, ok := c.out.(WriteBehind); ok { // and never a frame waiting for the last one's
		if err := w.WriteBehind(txInFlight); err != nil {
			warn("%s: bulk out: one transfer at a time: %v", kind, err)
		}
	}
	if notify != nil {
		if c.notify, err = d.Open(*notify); err != nil {
			return nil, fmt.Errorf("notifications: %w", err)
		}
	}
	c.link.Store(true) // until a notification says otherwise
	return c, nil
}

func (c *Card) start() {
	go c.receive()
	go c.send()
	if c.notify != nil {
		go c.notifications()
	}
}

func (c *Card) MAC() netdev.MAC { return c.mac }
func (c *Card) MTU() int        { return c.mtu }
func (c *Card) LinkUp() bool    { return c.link.Load() }

// Gone is closed when the device has gone.
func (c *Card) Gone() <-chan struct{} { return c.gone }

// Bus says the card is on USB: the stack routes through it only when no
// wired card has a link (W42-S02).
func (c *Card) Bus() string { return "usb" }

// register makes c the next ethN and forgets it when it is gone, so the
// stack lets it go (W42-S02).
func register(env *driver.Env, c *Card) string {
	name := netdev.RegisterNext(c)
	go func() {
		<-c.Gone()
		if netdev.Unregister(name, c) {
			env.Log.Infof("%s: gone", name)
		}
	}()
	return name
}

func (c *Card) Send(frame []byte) error {
	select {
	case <-c.gone:
		return errCardGone
	default:
	}
	select {
	case c.tx <- append([]byte(nil), frame...):
		return nil
	default:
		c.txBusy.Add(1)
		return netdev.ErrBusy
	}
}

func (c *Card) SetReceiver(f func([]byte)) {
	if f == nil {
		c.recv.Store(nil)
		return
	}
	c.recv.Store(&f)
}

func (c *Card) Stats() netdev.Stats {
	return netdev.Stats{RxFrames: c.rxFrames.Load(), RxBytes: c.rxBytesN.Load(), RxDropped: c.rxDropped.Load(),
		TxFrames: c.txFrames.Load(), TxBytes: c.txBytesN.Load(), TxBusy: c.txBusy.Load()}
}

// lost ends the card: the link goes down and every goroutine stops.
func (c *Card) lost(why error) {
	c.once.Do(func() {
		c.link.Store(false)
		c.warn("%s: %v; the card stops", c.Kind, why)
		close(c.gone)
	})
}

// retry says whether to go on after err: a stall is cleared (up to
// maxStalls in a row), anything else ends the card.
func (c *Card) retry(err error, ep Endpoint, stalls *int) bool {
	if errors.Is(err, ErrStall) && *stalls < maxStalls {
		*stalls++
		c.d.Control(Setup{RequestType: recipEndpoint, Request: reqClearFeat, Value: featureHalt, Index: uint16(ep.Address)}, nil)
		return true
	}
	c.lost(err)
	return false
}

func (c *Card) receive() {
	buf := make([]byte, c.f.rxBytes())
	stalls := 0
	for {
		n, err := c.in.Transfer(buf)
		if err != nil {
			if c.retry(err, c.inEP, &stalls) {
				continue
			}
			return
		}
		stalls = 0
		if err := c.f.unwrap(buf[:n], c.deliver); err != nil {
			c.rxDropped.Add(1)
		}
	}
}

// deliver hands one frame to the receiver, which keeps it.
func (c *Card) deliver(frame []byte) {
	if len(frame) < ethHeaderBytes {
		c.rxDropped.Add(1)
		return
	}
	f := c.recv.Load()
	if f == nil {
		c.rxDropped.Add(1)
		return
	}
	c.rxFrames.Add(1)
	c.rxBytesN.Add(uint64(len(frame)))
	(*f)(append([]byte(nil), frame...))
}

func (c *Card) send() {
	stalls := 0
	g, gathers := c.f.(gatherer)
	for {
		var frame []byte
		select {
		case frame = <-c.tx:
		case <-c.gone:
			return
		}
		q := [][]byte{frame}
		if gathers { // whatever else is queued goes with it; no frame waits for another
		more:
			for len(q) < gatherFrames {
				select {
				case f := <-c.tx:
					q = append(q, f)
				default:
					break more
				}
			}
		}
		for len(q) > 0 {
			block, took := c.f.wrap(q[0]), 1
			if gathers {
				block, took = g.gather(q)
			}
			sent := q[:took]
			q = q[took:]
			if block == nil {
				c.txBusy.Add(1)
				continue
			}
			if _, err := c.out.Transfer(block); err != nil {
				if !c.retry(err, c.outEP, &stalls) {
					return
				}
				continue // the frames are dropped, as a card's would be
			}
			stalls = 0
			for _, f := range sent {
				c.txFrames.Add(1)
				c.txBytesN.Add(uint64(len(f)))
			}
		}
	}
}

// notifications follows the link from CDC's NETWORK_CONNECTION (CDC 1.2
// §6.3.1); SPEED_CHANGE and others are read and passed over. A framing
// with notifications of its own (RNDIS) gets each through onNote. A stall
// ends only the notifications; any other error means the device is gone
// and ends the card, which says so once (W42-S05).
func (c *Card) notifications() {
	buf := make([]byte, notifyBytes)
	for {
		n, err := c.notify.Transfer(buf)
		if err != nil {
			if errors.Is(err, ErrStall) {
				c.warn("%s: notifications: %v", c.Kind, err)
				return
			}
			c.lost(err)
			return
		}
		if c.onNote != nil {
			c.onNote(buf[:n])
			continue
		}
		if n >= 8 && buf[0] == cdcNotifyType && buf[1] == cdcNetworkConnected {
			c.link.Store(buf[2] != 0 || buf[3] != 0)
		}
	}
}

// parseMAC reads a MAC written as 12 hex digits (CDC's iMACAddress).
func parseMAC(s string) (netdev.MAC, bool) {
	var m netdev.MAC
	if len(s) != 12 {
		return m, false
	}
	for i := 0; i < 6; i++ {
		var b byte
		for _, ch := range s[2*i : 2*i+2] {
			b <<= 4
			switch {
			case ch >= '0' && ch <= '9':
				b |= byte(ch - '0')
			case ch >= 'a' && ch <= 'f':
				b |= byte(ch - 'a' + 10)
			case ch >= 'A' && ch <= 'F':
				b |= byte(ch - 'A' + 10)
			default:
				return m, false
			}
		}
		m[i] = b
	}
	return m, true
}
