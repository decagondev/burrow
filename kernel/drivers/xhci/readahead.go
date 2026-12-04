// readahead.go - an IN pipe that keeps several transfers queued (W42-S07,
// usb.ReadAhead): each slot owns a DMA page and one Normal TRB on the
// endpoint's ring, so the device fills the next slot while the driver's
// goroutine takes the last. One transfer at a time cost a network card a
// whole round trip per frame (interrupt, wake-up, a new TRB, the doorbell):
// usb-net in RNDIS mode moved 1.4 MB/s under KVM. Transfers finish in ring
// order on one endpoint, so slots are taken oldest first. An error drops
// every queued slot (a stall's reset moved the dequeue pointer past them;
// anything else stops the endpoint first, so no old TRB writes a page a
// new one owns), and the next Transfer queues them all again. Never used
// on an OUT pipe. Docs: docs/04-plan/waves/WAVE-42-usb-tethering.md (S07).
package xhci

import "fmt"

// aheadSlot is one queued IN transfer.
type aheadSlot struct {
	buf []byte
	pa  uint64 // the page's address
	trb uint64 // its TRB's address while queued
	ch  chan TRB
}

// ahead is a pipe's read-ahead state, under the pipe's mutex.
type ahead struct {
	slots []aheadSlot
	next  int // the oldest queued slot
	size  int // bytes asked of each transfer
	armed bool
}

// ReadAhead keeps n transfers of up to size bytes queued from the next
// Transfer on (usb.ReadAhead). Calling it again changes nothing.
func (p *pipe) ReadAhead(n, size int) error {
	if n < 1 || size < 1 || size > pageBytes {
		return fmt.Errorf("read-ahead of %d transfers of %d bytes", n, size)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.in {
		return fmt.Errorf("read-ahead on an OUT endpoint")
	}
	if p.ahead != nil {
		return nil
	}
	a := &ahead{size: size}
	for range n {
		buf, pa, err := p.d.h.page()
		if err != nil {
			return err
		}
		a.slots = append(a.slots, aheadSlot{buf: buf, pa: pa})
	}
	p.ahead = a
	return nil
}

// queue puts slot i's TRB on the ring; the caller rings the doorbell. The
// endpoint is running, so the waiter is registered before the TRB exists.
func (p *pipe) queue(i int) {
	s := &p.ahead.slots[i]
	s.trb = p.ring.NextPA()
	s.ch = p.d.h.expect(s.trb)
	if pa := p.ring.Push(TRB{Param: s.pa, Status: uint32(p.ahead.size), Control: trbNormal<<ctlTypeSh | ctlISP | ctlIOC})[0]; pa != s.trb {
		panic("xhci: a one-TRB push was padded")
	}
}

func (p *pipe) doorbell() { p.d.h.ring(uint32(p.d.Slot), uint32(p.dci)) }

// transferAhead takes the oldest queued transfer and queues its slot
// again; the pipe's mutex is held.
func (p *pipe) transferAhead(b []byte) (int, error) {
	a := p.ahead
	if !a.armed {
		a.next = 0
		for i := range a.slots {
			p.queue(i)
		}
		a.armed = true
		p.doorbell()
	}
	s := &a.slots[a.next]
	var ev TRB
	select {
	case ev = <-s.ch:
	case <-p.d.gone:
		p.disarm(false)
		return 0, errGone
	}
	if err := p.d.result(ev, p.dci, p.ring); err != nil {
		c := ccError(ev.code()) // result reset the endpoint after a stall or a lost transfer
		p.disarm(!(int(c) == ccStall || c.lost()))
		return 0, err
	}
	n := copy(b, s.buf[:a.size-int(ev.Status&0xFFFFFF)])
	p.queue(a.next)
	p.doorbell()
	a.next = (a.next + 1) % len(a.slots)
	return n, nil
}

// disarm forgets every queued slot; stop says the endpoint still runs and
// must be stopped first (its dequeue pointer is then the ring's enqueue).
func (p *pipe) disarm(stop bool) {
	for _, s := range p.ahead.slots {
		p.d.h.forget(s.trb)
	}
	p.ahead.armed = false
	if stop {
		p.d.stopEndpoint(p.dci, p.ring) // a failure shows in the next Transfer's own error
	}
}
