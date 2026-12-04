// writebehind.go - an OUT pipe that keeps several transfers in flight
// (W42-S07, usb.WriteBehind): each Transfer copies its bytes into a slot's
// DMA page, queues the TRB and returns at once; it waits only when every
// slot is still in flight, for the oldest. One OUT transfer at a time cost
// a network card's sender a round trip per frame (usb-net in RNDIS mode
// sent 1.3 MB/s under KVM). A transfer's own error comes back from the
// Transfer that next needs its slot (its bytes are gone by then, as a
// card's frame is); every slot is then dropped, as in readahead.go.
// Never used on an IN pipe. Docs: docs/04-plan/waves/WAVE-42-usb-tethering.md (S07).
package xhci

import (
	"fmt"
	"time"
)

// outTimeout bounds the wait for an OUT transfer the device does not take.
const outTimeout = 10 * time.Second

// behind is a pipe's write-behind state, under the pipe's mutex.
type behind struct {
	slots []aheadSlot // ch is nil when the slot is free
	next  int         // the slot the next Transfer uses
}

// WriteBehind lets n OUT transfers be in flight at once from the next
// Transfer on (usb.WriteBehind). Calling it again changes nothing.
func (p *pipe) WriteBehind(n int) error {
	if n < 1 {
		return fmt.Errorf("write-behind of %d transfers", n)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.in {
		return fmt.Errorf("write-behind on an IN endpoint")
	}
	if p.behind != nil {
		return nil
	}
	w := &behind{}
	for range n {
		buf, pa, err := p.d.h.page()
		if err != nil {
			return err
		}
		w.slots = append(w.slots, aheadSlot{buf: buf, pa: pa})
	}
	p.behind = w
	return nil
}

// transferBehind queues b in the next slot, first waiting for that slot's
// last transfer if it is still in flight; the pipe's mutex is held.
func (p *pipe) transferBehind(b []byte) (int, error) {
	w := p.behind
	s := &w.slots[w.next]
	if s.ch != nil {
		if reset, err := p.finishBehind(s); err != nil {
			p.dropBehind(reset)
			return 0, err
		}
	}
	copy(s.buf, b)
	s.trb = p.ring.NextPA() // the endpoint may be running: the waiter first
	s.ch = p.d.h.expect(s.trb)
	p.ring.Push(TRB{Param: s.pa, Status: uint32(len(b)), Control: trbNormal<<ctlTypeSh | ctlIOC})
	p.doorbell()
	w.next = (w.next + 1) % len(w.slots)
	return len(b), nil
}

// finishBehind waits for slot s's transfer and frees the slot; settled
// says the endpoint needs no stop after an error (result reset it after a
// stall or a lost transfer, or the device is gone).
func (p *pipe) finishBehind(s *aheadSlot) (settled bool, err error) {
	var ev TRB
	select {
	case ev = <-s.ch:
	case <-p.d.gone:
		return true, errGone
	case <-time.After(outTimeout):
		p.d.h.drain() // an interrupt lost: the event may be on the ring
		select {
		case ev = <-s.ch:
		default:
			return false, errTimeout
		}
	}
	s.ch = nil
	c := ccError(ev.code())
	return int(c) == ccStall || c.lost(), p.d.result(ev, p.dci, p.ring)
}

// dropBehind forgets every slot still in flight after an error, stopping
// the endpoint first unless it is settled.
func (p *pipe) dropBehind(settled bool) {
	if !settled {
		p.d.stopEndpoint(p.dci, p.ring) // a failure shows in the next Transfer's own error
	}
	for i := range p.behind.slots {
		s := &p.behind.slots[i]
		if s.ch != nil {
			p.d.h.forget(s.trb)
			s.ch = nil
		}
	}
}
