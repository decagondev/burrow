// device.go is an addressed device as package usb sees it: control
// transfers on endpoint 0 (setup, data and status stages; a stall resets
// the endpoint and moves its ring past the transfer) and pipes on the
// endpoints a class driver opens (Configure Endpoint). Data goes through a
// DMA page per endpoint, copied to and from the caller's Go memory.
package xhci

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"burrow/kernel/usb"
)

const controlTimeout = 2 * time.Second

var errGone = errors.New("the device was detached")

// Device is a device with a slot and an address.
type Device struct {
	h       *Controller
	Slot    int
	Port    int
	Speed   usb.Speed
	Desc    usb.DeviceDescriptor
	Config  usb.Config
	Configs []usb.Config // every one offered; Config is usb.Choose's pick (W42-S01)
	Product string

	place place         // where it is: root port, route, TT (W28-S02)
	gone  chan struct{} // closed when the device is detached
	freed chan struct{} // closed when its slot is given back: nothing of it is on the bus
	once  sync.Once

	cmu      sync.Mutex // children
	children map[int]*Device
	hub      bool // MakeHub was called
	hubPorts int
	think    int
	multiTT  bool

	mu      sync.Mutex // endpoint 0, the input context
	in      []byte
	inPA    uint64
	ep0     *Ring
	data    []byte
	dataPA  uint64
	mps0    int
	lastDCI int
	isoSet  uint32 // isochronous endpoints that were configured (bit: DCI)
}

// controlRetries are the pauses before each retry of a control transfer
// that failed with a transaction error or babble (BUG-0081): a real device
// may miss a request while it wakes up (a ThinkCentre E73's boot stick
// missed one setup packet in two), and Linux's usb_get_descriptor retries
// too. The endpoint was reset by result, so the retry starts clean.
var controlRetries = []time.Duration{10 * time.Millisecond, 50 * time.Millisecond, 100 * time.Millisecond}

// Gone is closed when the device is detached (W42-S06: a USB disk leaves
// the block layer then; usb.Detacher).
func (d *Device) Gone() <-chan struct{} { return d.gone }

// Control runs a control transfer (spec §4.11.2.2), retrying one the bus
// lost (BUG-0081); a stall is the device's answer and is never retried.
func (d *Device) Control(s usb.Setup, data []byte) (int, error) {
	n, err := d.control1(s, data)
	for _, pause := range controlRetries {
		var cc ccError
		if err == nil || !errors.As(err, &cc) || !cc.lost() {
			break
		}
		time.Sleep(pause)
		n, err = d.control1(s, data)
	}
	return n, err
}

// control1 is one try of a control transfer.
func (d *Device) control1(s usb.Setup, data []byte) (int, error) {
	if len(data) > pageBytes || len(data) != int(s.Length) {
		return 0, fmt.Errorf("control transfer of %d bytes (wLength %d)", len(data), s.Length)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	sb := s.Bytes()
	trt, statusDir := uint32(0), uint32(ctlDirIn)
	if len(data) > 0 {
		trt, statusDir = 2, ctlDirIn
		if s.In() {
			trt, statusDir = 3, 0
		} else {
			copy(d.data, data)
		}
	}
	td := []TRB{{Param: le.Uint64(sb[:]), Status: 8, Control: trbSetup<<ctlTypeSh | ctlIDT | trt<<ctlTRTSh}}
	if len(data) > 0 {
		dir := uint32(0)
		if s.In() {
			dir = ctlDirIn
		}
		td = append(td, TRB{Param: d.dataPA, Status: uint32(len(data)), Control: trbData<<ctlTypeSh | dir | ctlISP | ctlIOC})
	}
	td = append(td, TRB{Control: trbStatus<<ctlTypeSh | statusDir | ctlIOC})
	pas := d.ep0.Push(td...)
	// BUG-0080: an error is reported on the TRB it hit, the Setup stage's
	// too (a transaction error while a device wakes up), so every stage
	// has a waiter; one that was missed looked like a 2 s timeout, and the
	// halted endpoint failed every request after it.
	stage := map[uint64]string{pas[0]: "setup stage", pas[len(pas)-1]: "status stage"}
	if len(data) > 0 {
		stage[pas[1]] = "data stage"
	}
	ch := make(chan TRB, len(pas))
	for _, pa := range pas {
		d.h.expectOn(pa, ch)
	}
	d.h.ring(uint32(d.Slot), 1)
	n, done := 0, map[uint64]bool{}
	for {
		ev, err := d.h.awaitAny(ch, controlTimeout)
		if err != nil {
			d.h.forgetAll(pas)
			pending := "status stage"
			for _, pa := range pas[1:] {
				if !done[pa] {
					pending = stage[pa]
					break
				}
			}
			if serr := d.stopEndpoint(1, d.ep0); serr != nil {
				err = fmt.Errorf("%w, then %v", err, serr)
			}
			return 0, fmt.Errorf("request %#x: %s: %w", s.Request, pending, err)
		}
		done[ev.Param] = true
		if err := d.result(ev, 1, d.ep0); err != nil {
			d.h.forgetAll(pas)
			return 0, fmt.Errorf("request %#x: %s: %w", s.Request, stage[ev.Param], err)
		}
		if len(data) > 0 && ev.Param == pas[1] {
			n = len(data) - int(ev.Status&0xFFFFFF)
			if s.In() {
				copy(data, d.data[:n])
			}
		}
		if done[pas[len(pas)-1]] && (len(data) == 0 || done[pas[1]]) { // both, in either order
			return n, nil
		}
	}
}

// result turns a transfer event into an error; an error that halts the
// endpoint (a stall, and since BUG-0080 a transaction error, babble or a
// split transaction error, spec §4.10.2) resets it first, so its next
// transfer runs.
func (d *Device) result(ev TRB, dci int, r *Ring) error {
	switch ev.code() {
	case ccSuccess, ccShortPacket:
		return nil
	case ccStall:
		if err := d.resetEndpoint(dci, r); err != nil {
			return fmt.Errorf("stall, then %w", err)
		}
		return usb.ErrStall
	case ccBabble, ccTransaction, ccSplit:
		if err := d.resetEndpoint(dci, r); err != nil {
			return fmt.Errorf("%w, then %w", ccError(ev.code()), err)
		}
	}
	return ccError(ev.code())
}

// ccError is a transfer's completion code as an error (BUG-0081).
type ccError int

func (c ccError) Error() string { return fmt.Sprintf("completion code %d", int(c)) }

// lost says the bus lost the transfer (no handshake, babble): worth a retry.
func (c ccError) lost() bool { return c == ccTransaction || c == ccBabble || c == ccSplit }

// stopEndpoint takes back a transfer that never finished (BUG-0080): Stop
// Endpoint (or Reset Endpoint, when it halted without a word), then the
// dequeue pointer past it, so the next request is not queued behind it.
func (d *Device) stopEndpoint(dci int, r *Ring) error {
	slot := uint32(d.Slot) << ctlSlotSh
	if _, err := d.h.command(TRB{Control: cmdStopEP<<ctlTypeSh | slot | uint32(dci)<<ctlEPSh}); err != nil {
		if _, rerr := d.h.command(TRB{Control: cmdResetEP<<ctlTypeSh | slot | uint32(dci)<<ctlEPSh}); rerr != nil {
			return fmt.Errorf("stop: %v; reset: %v", err, rerr)
		}
	}
	_, err := d.h.command(TRB{Param: r.EnqueuePA(), Control: cmdSetDequeue<<ctlTypeSh | slot | uint32(dci)<<ctlEPSh})
	return err
}

// resetEndpoint clears a halted endpoint and moves its dequeue pointer to
// the ring's enqueue pointer: what was queued after the stall is dropped
// (spec §4.6.8, §4.6.10).
func (d *Device) resetEndpoint(dci int, r *Ring) error {
	slot := uint32(d.Slot) << ctlSlotSh
	if _, err := d.h.command(TRB{Control: cmdResetEP<<ctlTypeSh | slot | uint32(dci)<<ctlEPSh}); err != nil {
		return err
	}
	_, err := d.h.command(TRB{Param: r.EnqueuePA(), Control: cmdSetDequeue<<ctlTypeSh | slot | uint32(dci)<<ctlEPSh})
	return err
}

// Open configures an endpoint (Configure Endpoint) and returns its pipe.
func (d *Device) Open(ep usb.Endpoint) (usb.Pipe, error) {
	typ := epType(ep)
	if typ == 0 {
		return nil, fmt.Errorf("endpoint %#x: transfer type %d not served", ep.Address, ep.Type())
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	ring, ringPA, err := d.h.page()
	if err != nil {
		return nil, err
	}
	buf, bufPA, err := d.h.page()
	if err != nil {
		return nil, err
	}
	x := dci(ep)
	d.lastDCI = max(d.lastDCI, x)
	l := d.h.ctx
	l.inputControl(d.in, 1<<0|1<<x)
	l.slotContext(d.in, d.slotInfo())
	l.endpointContext(d.in, x, typ, int(ep.MaxPacket), interval(d.Speed, ep), ringPA)
	if _, err := d.h.command(TRB{Param: d.inPA, Control: cmdConfigureEP<<ctlTypeSh | uint32(d.Slot)<<ctlSlotSh}); err != nil {
		return nil, fmt.Errorf("endpoint %#x: %w", ep.Address, err)
	}
	return &pipe{d: d, dci: x, in: ep.In(), ring: NewRing(ring, ringPA, trbNoOp), buf: buf, bufPA: bufPA,
		wait: ep.Type() != usb.XferInterrupt}, nil
}

// pipe is an open interrupt or bulk endpoint.
type pipe struct {
	mu     sync.Mutex
	d      *Device
	dci    int
	in     bool
	ring   *Ring
	buf    []byte
	bufPA  uint64
	wait   bool    // bounded waits (bulk); an interrupt IN waits for the device
	ahead  *ahead  // W42-S07: several IN transfers queued (readahead.go)
	behind *behind // W42-S07: several OUT transfers in flight (writebehind.go)
}

// Transfer moves up to one page (spec §4.11.2.1: one Normal TRB).
func (p *pipe) Transfer(b []byte) (int, error) {
	if len(b) > pageBytes {
		return 0, fmt.Errorf("transfer of %d bytes", len(b))
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ahead != nil {
		return p.transferAhead(b)
	}
	if p.behind != nil {
		return p.transferBehind(b)
	}
	if !p.in {
		copy(p.buf, b)
	}
	pa := p.ring.Push(TRB{Param: p.bufPA, Status: uint32(len(b)), Control: trbNormal<<ctlTypeSh | ctlISP | ctlIOC})[0]
	ch := p.d.h.expect(pa)
	p.d.h.ring(uint32(p.d.Slot), uint32(p.dci))
	timeout := time.Duration(0)
	if p.wait {
		timeout = 10 * time.Second
	}
	var ev TRB
	var err error
	if timeout == 0 { // an interrupt IN: until a report, or the device goes
		select {
		case ev = <-ch:
		case <-p.d.gone:
			p.d.h.forget(pa)
			return 0, errGone
		}
	} else {
		ev, err = p.d.h.await(ch, pa, timeout)
	}
	if err == nil {
		err = p.d.result(ev, p.dci, p.ring)
	}
	if err != nil {
		return 0, err
	}
	n := len(b) - int(ev.Status&0xFFFFFF)
	if p.in {
		copy(b, p.buf[:n])
	}
	return n, nil
}

// WaitForever makes the pipe's transfers wait for the device with no time
// limit, as an interrupt IN's do (usb.Patient; W42-S01: a network card's
// bulk IN waits for the next frame).
func (p *pipe) WaitForever() {
	p.mu.Lock()
	p.wait = false
	p.mu.Unlock()
}
