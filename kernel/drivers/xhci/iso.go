// iso.go is an isochronous endpoint's pipe (W60-S06, usb.IsoPipe; spec
// §4.10.3, §4.11.2.3, §4.14.2): a packet is one Isoch TRB with a buffer of
// its own that never crosses a page, queued "as soon as possible", so that
// packets follow each other an interval apart for as long as the ring has
// some. Only a group's last packet interrupts. Such an endpoint does not
// halt: a lost packet is passed over. Events are taken in the interrupt's
// goroutine and may be missing for packets the controller had no time for;
// one of a later packet settles those before it. Never runs a command from
// an event. Docs: docs/04-plan/waves/WAVE-60-chat-and-calls.md (S06).
package xhci

import (
	"fmt"
	"sync"
	"time"

	"burrow/kernel/usb"
)

const maxIsoPackets = 2048 // queued on one pipe

// isoPipe is an open isochronous endpoint.
type isoPipe struct {
	d        *Device
	dci      int
	in       bool
	plan     usb.IsoPlan
	bytes    int // most in a packet
	burst    int // packets on the bus in one burst
	maxp     int
	interval time.Duration
	pages    []segment

	mu     sync.Mutex
	ring   *Ring
	groups []isoGroup
	oldest int // the oldest queued group
	queued int
	missed bool // the controller passed over packets without saying which
	closed bool
}

type isoGroup struct {
	packets []isoPacket
	n       int // of them queued
	at      int // the oldest not settled
}

type isoPacket struct {
	buf []byte
	pa  uint64
	trb uint64
}

func isoKey(slot, dci int) int { return slot<<5 | dci }

// OpenIso configures an isochronous endpoint, again if it was open before
// with another alternate setting (usb.IsoDevice).
func (d *Device) OpenIso(ep usb.Endpoint, plan usb.IsoPlan) (usb.IsoPipe, error) {
	p := &isoPipe{d: d, dci: dci(ep), in: ep.In(), plan: plan, bytes: isoBytes(d.Speed, ep), burst: 1 + int(ep.More),
		maxp: max(1, int(ep.MaxPacket)), interval: d.IsoInterval(ep)}
	n := plan.Packets * plan.Groups
	if ep.Type() != usb.XferIso || p.bytes < 1 || p.bytes > pageBytes || plan.Packets < 1 || plan.Groups < 2 || n > maxIsoPackets {
		return nil, fmt.Errorf("endpoint %#x: %d packets of %d bytes not served", ep.Address, n, p.bytes)
	}
	if d.Speed == usb.SpeedSuper {
		p.burst = 1 + int(ep.Burst)
	}
	if err := p.lay(n); err != nil {
		p.recycle()
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.lastDCI = max(d.lastDCI, p.dci)
	l := d.h.ctx
	l.inputControl(d.in, 1<<0|1<<p.dci)
	le.PutUint32(d.in, d.isoSet&(1<<p.dci)) // drop it first if it is there
	l.slotContext(d.in, d.slotInfo())
	l.isochContext(d.in, p.dci, d.Speed, ep, p.ring.base())
	if _, err := d.h.command(TRB{Param: d.inPA, Control: cmdConfigureEP<<ctlTypeSh | uint32(d.Slot)<<ctlSlotSh}); err != nil {
		p.recycle()
		return nil, fmt.Errorf("endpoint %#x: %w", ep.Address, err)
	}
	d.isoSet |= 1 << p.dci
	d.h.wmu.Lock()
	if d.h.isos == nil {
		d.h.isos = map[int]*isoPipe{}
	}
	d.h.isos[isoKey(d.Slot, p.dci)] = p
	d.h.wmu.Unlock()
	return p, nil
}

// IsoInterval is the time from one packet of ep to the next.
func (d *Device) IsoInterval(ep usb.Endpoint) time.Duration {
	unit := 125 * time.Microsecond
	if d.Speed == usb.SpeedFull {
		unit = time.Millisecond
	}
	return unit << (min(max(int(ep.Interval), 1), 16) - 1)
}

// lay gives the pipe a ring for n packets and each packet its buffer.
func (p *isoPipe) lay(n int) error {
	var segs []segment
	for range n/(ringTRBs-1) + 1 {
		g, err := p.page()
		if err != nil {
			return err
		}
		segs = append(segs, g)
	}
	p.ring = newRingOf(segs, trbNoOp)
	var cur segment
	left := 0
	p.groups = make([]isoGroup, p.plan.Groups)
	for i := range p.groups {
		p.groups[i].packets = make([]isoPacket, p.plan.Packets)
		for j := range p.groups[i].packets {
			if left < p.bytes {
				var err error
				if cur, err = p.page(); err != nil {
					return err
				}
				left = pageBytes
			}
			at := pageBytes - left
			p.groups[i].packets[j] = isoPacket{buf: cur.mem[at : at+p.bytes], pa: cur.pa + uint64(at)}
			left -= p.bytes
		}
	}
	return nil
}

// page is a zeroed page that is the pipe's until recycle.
func (p *isoPipe) page() (segment, error) {
	h := p.d.h
	h.wmu.Lock()
	var g segment
	if n := len(h.spare); n > 0 {
		g, h.spare = h.spare[n-1], h.spare[:n-1]
	}
	h.wmu.Unlock()
	if g.mem == nil {
		mem, pa, err := h.page()
		if err != nil {
			return g, err
		}
		g = segment{mem[:pageBytes], pa}
	} else {
		clear(g.mem)
	}
	p.pages = append(p.pages, g)
	return g, nil
}

func (p *isoPipe) recycle() {
	p.d.h.wmu.Lock()
	p.d.h.spare = append(p.d.h.spare, p.pages...)
	p.d.h.wmu.Unlock()
	p.pages = nil
}

func (p *isoPipe) PacketBytes() int        { return p.bytes }
func (p *isoPipe) Interval() time.Duration { return p.interval }
func (p *isoPipe) Queued() int             { p.mu.Lock(); defer p.mu.Unlock(); return p.queued }

// push queues packet i of g with n bytes. The caller rings the doorbell.
func (p *isoPipe) push(g *isoGroup, i, n int) {
	ctl := uint32(trbIsoch<<ctlTypeSh | ctlSIA)
	onBus := max(1, (n+p.maxp-1)/p.maxp)
	ctl |= uint32((onBus+p.burst-1)/p.burst-1)<<ctlTBCSh | uint32((onBus-1)%p.burst)<<ctlTLBPCSh
	last := i == g.n-1
	if p.in || last { // an OUT packet's end is of no interest
		ctl |= ctlIOC
		if !last {
			ctl |= ctlBEI
		}
	}
	g.packets[i].trb = p.ring.NextPA()
	p.ring.Push(TRB{Param: g.packets[i].pa, Status: uint32(n), Control: ctl})
}

// Send queues a group (usb.IsoPipe).
func (p *isoPipe) Send(data []byte, sizes []int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || p.in || p.queued == len(p.groups) || len(sizes) == 0 || len(sizes) > p.plan.Packets {
		return false
	}
	g := &p.groups[(p.oldest+p.queued)%len(p.groups)]
	g.n, g.at = len(sizes), 0
	for i, n := range sizes {
		n = min(n, p.bytes, len(data))
		copy(g.packets[i].buf, data[:n])
		data = data[n:]
		p.push(g, i, n)
	}
	p.queued++
	p.d.h.ring(uint32(p.d.Slot), uint32(p.dci))
	return true
}

// listenAgain queues the next free group of an IN pipe; the mutex is held.
func (p *isoPipe) listenAgain() {
	g := &p.groups[(p.oldest+p.queued)%len(p.groups)]
	g.n, g.at = len(g.packets), 0
	for i := range g.packets {
		p.push(g, i, p.bytes)
	}
	p.queued++
}

// Listen starts an IN pipe (usb.IsoPipe).
func (p *isoPipe) Listen() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || !p.in {
		return
	}
	for p.queued < len(p.groups) {
		p.listenAgain()
	}
	p.d.h.ring(uint32(p.d.Slot), uint32(p.dci))
}

// Close stops the endpoint and gives its pages back (usb.IsoPipe).
func (p *isoPipe) Close() {
	p.mu.Lock()
	was := p.closed
	p.closed = true
	p.mu.Unlock()
	if was {
		return
	}
	h := p.d.h
	h.wmu.Lock()
	if key := isoKey(p.d.Slot, p.dci); h.isos[key] == p {
		delete(h.isos, key)
	}
	h.wmu.Unlock()
	select {
	case <-p.d.gone:
		<-p.d.freed // until then the controller may write to them
	default:
		if err := p.d.stopEndpoint(p.dci, p.ring); err != nil {
			select {
			case <-p.d.gone:
				<-p.d.freed
			default:
				return // it may still run: its pages are lost rather than used twice
			}
		}
	}
	p.recycle()
}
