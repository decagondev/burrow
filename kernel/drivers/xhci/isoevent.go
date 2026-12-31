// isoevent.go is what an isochronous pipe (iso.go) makes of the controller's
// events (W60-S06, spec §4.10.3.2): which packets are over, what each
// brought, and which the controller passed over without a word. It runs in
// the interrupt's goroutine: never a command here, never a wait.
package xhci

// Completion codes of isochronous endpoints (spec §6.4.5).
const (
	ccRingUnderrun  = 14
	ccRingOverrun   = 15
	ccMissedService = 23
)

// isoEvent gives a transfer event to the isochronous pipe it is for.
func (h *Controller) isoEvent(t TRB) bool {
	h.wmu.Lock()
	p := h.isos[isoKey(t.slot(), t.endpoint())]
	h.wmu.Unlock()
	if p == nil {
		return false
	}
	for n := p.event(t); n > 0 && !p.in && p.plan.Done != nil; n-- {
		p.plan.Done()
	}
	return true
}

// forgetIsos drops a detached device's pipes: its slot's number is given to
// the next device.
func (h *Controller) forgetIsos(slot int) {
	h.wmu.Lock()
	defer h.wmu.Unlock()
	for key, p := range h.isos {
		if p.d.Slot == slot {
			delete(h.isos, key)
		}
	}
}

// event settles the packets up to the event's, and returns how many groups
// that ended.
func (p *isoPipe) event(t TRB) (ended int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return 0
	}
	switch code := t.code(); {
	case code == ccMissedService && !p.has(t.Param):
		p.missed = true // the next event's packet says up to where
		return 0
	case code == ccRingUnderrun || code == ccRingOverrun:
		if !p.missed {
			return 0 // every packet had its event
		}
		t.Param = 0
	case !p.has(t.Param):
		return 0
	}
	p.missed = false
	for p.queued > 0 {
		g := &p.groups[p.oldest]
		hit := false
		for ; g.at < g.n && !hit; g.at++ {
			hit = g.packets[g.at].trb == t.Param
			p.settle(&g.packets[g.at], t, hit)
		}
		if g.at < g.n {
			break
		}
		p.oldest, p.queued, ended = (p.oldest+1)%len(p.groups), p.queued-1, ended+1
		if hit {
			break
		}
	}
	if p.in && ended > 0 {
		for range ended {
			p.listenAgain()
		}
		p.d.h.ring(uint32(p.d.Slot), uint32(p.dci))
	}
	return ended
}

// has says whether the TRB at pa is of a queued packet.
func (p *isoPipe) has(pa uint64) bool {
	for i := range p.queued {
		g := &p.groups[(p.oldest+i)%len(p.groups)]
		for j := g.at; j < g.n; j++ {
			if g.packets[j].trb == pa {
				return true
			}
		}
	}
	return false
}

// settle hands on what an IN packet brought; t is its event if hit.
func (p *isoPipe) settle(k *isoPacket, t TRB, hit bool) {
	if !p.in || p.plan.Got == nil {
		return
	}
	if c := t.code(); !hit || c != ccSuccess && c != ccShortPacket {
		p.plan.Got(nil)
		return
	}
	p.plan.Got(k.buf[:max(0, p.bytes-int(t.Status&0xFFFFFF))])
}
