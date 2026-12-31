// ring.go is the TRB rings (spec §4.9): a producer ring (the command ring,
// each endpoint's transfer ring) of one page, or of several since W60-S06,
// each closed by a Link TRB to the next, the last of which toggles the cycle
// bit, and the event ring the controller produces into. Pure: a ring is its
// pages' bytes and physical addresses. A TRB's control
// word, which holds the cycle bit, is written last and atomically, so the
// controller never sees a half-written TRB as its own; a transfer
// descriptor never straddles the Link TRB (the gap is filled with no-ops).
package xhci

import (
	"sync/atomic"
	"unsafe"
)

const (
	trbBytes = 16
	ringTRBs = pageBytes / trbBytes // the last one is the Link TRB
)

// TRB types (spec §6.4.6).
const (
	trbNormal       = 1
	trbSetup        = 2
	trbData         = 3
	trbStatus       = 4
	trbIsoch        = 5 // W60-S06
	trbLink         = 6
	trbNoOp         = 8
	cmdEnableSlot   = 9
	cmdDisableSlot  = 10
	cmdAddress      = 11
	cmdConfigureEP  = 12
	cmdEvaluate     = 13
	cmdResetEP      = 14
	cmdStopEP       = 15 // BUG-0080
	cmdSetDequeue   = 16
	cmdNoOp         = 23
	evTransfer      = 32
	evCommand       = 33
	evPortStatus    = 34
	evHostCtrlError = 37
)

// Control word bits.
const (
	ctlCycle   = 1 << 0
	ctlToggle  = 1 << 1 // Link: toggle the cycle bit
	ctlISP     = 1 << 2 // interrupt on short packet
	ctlChain   = 1 << 4
	ctlIOC     = 1 << 5
	ctlIDT     = 1 << 6 // immediate data (the setup packet)
	ctlTBCSh   = 7      // Isoch: bursts of the packet, less one
	ctlBEI     = 1 << 9 // the event raises no interrupt of its own
	ctlTypeSh  = 10
	ctlDirIn   = 1 << 16 // Data, Status stages
	ctlTRTSh   = 16      // Setup: transfer type 0 none, 2 OUT, 3 IN
	ctlTLBPCSh = 16      // Isoch: packets in its last burst, less one
	ctlSIA     = 1 << 31 // Isoch: in the next interval there is
	ctlSlotSh  = 24      // commands, events
	ctlEPSh    = 16      // events, Reset Endpoint: the endpoint's DCI
	statusCCSh = 24      // events: the completion code
)

// Completion codes (spec §6.4.5).
const (
	ccSuccess     = 1
	ccBabble      = 3 // BUG-0080: these halt the endpoint too
	ccTransaction = 4
	ccStall       = 6
	ccShortPacket = 13
	ccSplit       = 36
)

// TRB is one transfer request block.
type TRB struct {
	Param   uint64
	Status  uint32
	Control uint32
}

func (t TRB) typ() int      { return int(t.Control>>ctlTypeSh) & 0x3F }
func (t TRB) code() int     { return int(t.Status >> statusCCSh) }
func (t TRB) slot() int     { return int(t.Control >> ctlSlotSh) }
func (t TRB) endpoint() int { return int(t.Control>>ctlEPSh) & 0x1F }

func control32(mem []byte, i int) *uint32 {
	return (*uint32)(unsafe.Pointer(&mem[i*trbBytes+12]))
}

// Ring is a producer ring.
type Ring struct {
	segs  []segment
	seg   int // the segment and entry to be written next
	enq   int
	cycle uint32
	noop  int // the no-op type that pads this ring (trbNoOp or cmdNoOp)
}

// segment is one page of a ring.
type segment struct {
	mem []byte
	pa  uint64
}

// NewRing lays a ring on a zeroed page; its Link TRB points at its start.
func NewRing(mem []byte, pa uint64, noop int) *Ring { return newRingOf([]segment{{mem, pa}}, noop) }

// newRingOf lays a ring on zeroed pages, each linked to the next.
func newRingOf(segs []segment, noop int) *Ring {
	for i, g := range segs {
		le.PutUint64(g.mem[(ringTRBs-1)*trbBytes:], segs[(i+1)%len(segs)].pa)
	}
	return &Ring{segs: segs, cycle: 1, noop: noop}
}

func (r *Ring) base() uint64 { return r.segs[0].pa }

// DequeuePA is where the controller starts: the ring's base, cycle 1.
func (r *Ring) DequeuePA() uint64 { return r.base() | 1 }

// NextPA is where a one-TRB Push will write (one TRB never needs padding:
// enq is at most two below the Link TRB). W42-S07: a running endpoint may
// finish the TRB before Push returns, so its event's waiter is set first.
func (r *Ring) NextPA() uint64 { return r.segs[r.seg].pa + uint64(r.enq*trbBytes) }

// EnqueuePA is the next TRB to be written, with the producer's cycle: Set
// TR Dequeue Pointer's argument after a stall.
func (r *Ring) EnqueuePA() uint64 { return r.NextPA() | uint64(r.cycle) }

func (r *Ring) put(t TRB) uint64 {
	mem, off := r.segs[r.seg].mem, r.enq*trbBytes
	le.PutUint64(mem[off:], t.Param)
	le.PutUint32(mem[off+8:], t.Status)
	pa := r.NextPA()
	atomic.StoreUint32(control32(mem, r.enq), t.Control&^ctlCycle|r.cycle)
	if r.enq++; r.enq == ringTRBs-1 {
		link := uint32(trbLink << ctlTypeSh)
		last := r.seg == len(r.segs)-1
		if last {
			link |= ctlToggle
		}
		atomic.StoreUint32(control32(mem, r.enq), link|r.cycle)
		r.enq, r.seg = 0, (r.seg+1)%len(r.segs)
		if last {
			r.cycle ^= 1
		}
	}
	return pa
}

// Push writes a transfer descriptor (or one command) and returns each
// TRB's physical address, the key of its event. The caller rings the
// doorbell.
func (r *Ring) Push(td ...TRB) []uint64 {
	if len(td) > ringTRBs/2 {
		panic("xhci: transfer descriptor longer than half a ring")
	}
	for r.enq+len(td) > ringTRBs-1 {
		r.put(TRB{Control: uint32(r.noop) << ctlTypeSh})
	}
	pas := make([]uint64, len(td))
	for i, t := range td {
		pas[i] = r.put(t)
	}
	return pas
}

// EventRing is the event ring of interrupter 0: one page, or several since
// W60-S06 (an isochronous endpoint may report 8000 packets a second, and
// one page holds 256 events).
type EventRing struct {
	segs  []segment
	seg   int
	deq   int
	cycle uint32
}

func NewEventRing(segs ...segment) *EventRing { return &EventRing{segs: segs, cycle: 1} }

// table writes the segment table the controller finds the pages by.
func (e *EventRing) table(erst []byte) {
	for i, g := range e.segs {
		le.PutUint64(erst[16*i:], g.pa)
		le.PutUint32(erst[16*i+8:], ringTRBs)
	}
}

// Next takes the next event the controller wrote, if there is one.
func (e *EventRing) Next() (TRB, bool) {
	mem := e.segs[e.seg].mem
	ctl := atomic.LoadUint32(control32(mem, e.deq))
	if ctl&ctlCycle != e.cycle {
		return TRB{}, false
	}
	off := e.deq * trbBytes
	t := TRB{Param: le.Uint64(mem[off:]), Status: le.Uint32(mem[off+8:]), Control: ctl}
	if e.deq++; e.deq == ringTRBs {
		e.deq = 0
		if e.seg++; e.seg == len(e.segs) {
			e.seg, e.cycle = 0, e.cycle^1
		}
	}
	return t, true
}

// DequeuePA is what ERDP gets after the events are taken: the low bits say
// which segment it is in (spec §5.5.2.3.3).
func (e *EventRing) DequeuePA() uint64 {
	return e.segs[e.seg].pa + uint64(e.deq*trbBytes) | uint64(e.seg)
}
