package xhci

// iso_test.go - W60-S06: isochronous pipes against the fake controller: the
// TRBs they queue, what events (and missing events) make of the packets, a
// ring and an event ring of several pages, and the endpoint's context.

import (
	"bytes"
	"testing"
	"time"

	"burrow/kernel/usb"
)

func isoRig(t *testing.T) *fakeHC {
	f := newFakeHC(t)
	next := uint64(0x100000)
	f.h.ctx = 32
	f.h.dma = func() (uint64, []byte, error) {
		next += pageBytes
		return next, make([]byte, pageBytes), nil
	}
	f.d.in, f.d.Speed, f.d.freed = make([]byte, pageBytes), usb.SpeedFull, make(chan struct{})
	f.answer = func(uint64) (int, int, bool) { return 0, 0, false }
	return f
}

func (f *fakeHC) isoDone(p *isoPipe, group, packet, code, residual int) {
	pa := uint64(0)
	if group >= 0 {
		pa = p.groups[group].packets[packet].trb
	}
	f.h.dispatch(TRB{Param: pa, Status: uint32(code)<<statusCCSh | uint32(residual),
		Control: evTransfer<<ctlTypeSh | uint32(f.d.Slot)<<ctlSlotSh | uint32(p.dci)<<ctlEPSh})
}

func isoTRB(p *isoPipe, pa uint64) TRB {
	for _, g := range p.ring.segs {
		if pa >= g.pa && pa < g.pa+pageBytes {
			b := g.mem[pa-g.pa:]
			return TRB{Param: le.Uint64(b), Status: le.Uint32(b[8:]), Control: le.Uint32(b[12:])}
		}
	}
	return TRB{}
}

var speaker = usb.Endpoint{Address: 0x01, Attributes: 0x09, MaxPacket: 192, Interval: 1}
var microphone = usb.Endpoint{Address: 0x82, Attributes: 0x05, MaxPacket: 96, Interval: 1}

func TestIsoSendQueuesPacketsAndDoneFollowsTheLast(t *testing.T) {
	f := isoRig(t)
	done := 0
	pipe, err := f.d.OpenIso(speaker, usb.IsoPlan{Packets: 3, Groups: 2, Done: func() { done++ }})
	if err != nil {
		t.Fatal(err)
	}
	p := pipe.(*isoPipe)
	if p.Interval() != time.Millisecond || p.PacketBytes() != 192 {
		t.Errorf("interval %v, %d bytes", p.Interval(), p.PacketBytes())
	}
	data := bytes.Repeat([]byte{1, 2, 3, 4}, 130)
	if !p.Send(data, []int{176, 176, 168}) || !p.Send(data, []int{192}) || p.Send(data, []int{192}) {
		t.Fatal("two groups go, a third does not")
	}
	for i, n := range []uint32{176, 176, 168} {
		k := p.groups[0].packets[i]
		tr := isoTRB(p, k.trb)
		if tr.typ() != trbIsoch || tr.Param != k.pa || tr.Status != n || tr.Control&ctlSIA == 0 ||
			tr.Control&ctlIOC != 0 != (i == 2) || !bytes.Equal(k.buf[:n], data[i*176:i*176+int(n)]) {
			t.Errorf("packet %d: %+v", i, tr)
		}
	}
	f.isoDone(p, 0, 2, ccSuccess, 0)
	if done != 1 || p.Queued() != 1 {
		t.Errorf("done %d, queued %d after the first group", done, p.Queued())
	}
	f.isoDone(p, -1, 0, ccMissedService, 0) // it does not say which
	f.isoDone(p, -1, 0, ccRingUnderrun, 0)  // so the ring's end settles them
	if done != 2 || p.Queued() != 0 {
		t.Errorf("done %d, queued %d after a missed group", done, p.Queued())
	}
	f.isoDone(p, -1, 0, ccRingUnderrun, 0)
	if done != 2 || !p.Send(data, []int{192}) {
		t.Errorf("done %d, and the pipe goes on", done)
	}
}

func TestIsoListenHandsOnPacketsAndLosses(t *testing.T) {
	f := isoRig(t)
	var got []int // each packet's length, -1 for a lost one
	pipe, err := f.d.OpenIso(microphone, usb.IsoPlan{Packets: 2, Groups: 2, Got: func(b []byte) {
		if b == nil {
			got = append(got, -1)
			return
		}
		got = append(got, len(b))
	}})
	if err != nil {
		t.Fatal(err)
	}
	p := pipe.(*isoPipe)
	p.Listen()
	if first := isoTRB(p, p.groups[0].packets[0].trb); first.Control&(ctlIOC|ctlBEI) != ctlIOC|ctlBEI {
		t.Errorf("a group's first packet: control %#x, want an event without an interrupt", first.Control)
	}
	f.isoDone(p, 0, 0, ccShortPacket, 96-88)
	f.isoDone(p, 0, 1, ccSuccess, 0)
	if p.Queued() != 2 {
		t.Errorf("%d groups queued, want the first again", p.Queued())
	}
	f.isoDone(p, 1, 1, ccSuccess, 0) // no event for the one before
	f.isoDone(p, 0, 0, ccTransaction, 96)
	if want := []int{88, 96, -1, 96, -1}; !equalInts(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	p.Close()
	f.isoDone(p, 0, 1, ccSuccess, 0)
	if len(got) != 5 {
		t.Error("a packet after Close")
	}
	if again, err := f.d.OpenIso(microphone, usb.IsoPlan{Packets: 2, Groups: 2}); err != nil || again == nil {
		t.Errorf("open again: %v", err)
	}
	if drop := le.Uint32(f.d.in); drop != 1<<5 {
		t.Errorf("drop flags %#x, want endpoint 5's", drop)
	}
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestIsoCloseAfterTheDeviceWent(t *testing.T) {
	f := isoRig(t)
	pipe, err := f.d.OpenIso(speaker, usb.IsoPlan{Packets: 8, Groups: 4})
	if err != nil {
		t.Fatal(err)
	}
	f.h.dcbaa = make([]byte, pageBytes)
	closed := make(chan struct{})
	go func() { pipe.Close(); close(closed) }()
	f.d.release()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("Close hangs after the device was pulled out")
	}
	if len(f.h.isos) != 0 {
		t.Error("the pipe is still in the table")
	}
}

func TestRingOfTwoPagesTogglesOnce(t *testing.T) {
	segs := []segment{{make([]byte, pageBytes), 0x1000}, {make([]byte, pageBytes), 0x5000}}
	r := newRingOf(segs, trbNoOp)
	seen := map[uint64]int{}
	for i := range 2 * (ringTRBs - 1) {
		pa := r.Push(TRB{Param: uint64(i)})[0]
		seen[pa]++
	}
	if len(seen) != 2*(ringTRBs-1) || r.NextPA() != 0x1000 || r.cycle != 0 {
		t.Fatalf("%d places, next %#x, cycle %d", len(seen), r.NextPA(), r.cycle)
	}
	link := func(i int) (uint64, uint32) {
		b := segs[i].mem[(ringTRBs-1)*trbBytes:]
		return le.Uint64(b), le.Uint32(b[12:])
	}
	if to, c := link(0); to != 0x5000 || c&ctlToggle != 0 {
		t.Errorf("first link to %#x, control %#x", to, c)
	}
	if to, c := link(1); to != 0x1000 || c&ctlToggle == 0 {
		t.Errorf("last link to %#x, control %#x", to, c)
	}
}

func TestEventRingOfTwoPages(t *testing.T) {
	segs := []segment{{make([]byte, pageBytes), 0x1000}, {make([]byte, pageBytes), 0x5000}}
	e := NewEventRing(segs...)
	put := func(i int, cycle uint32) {
		b := segs[i/ringTRBs%2].mem[i%ringTRBs*trbBytes:]
		le.PutUint64(b, uint64(i))
		le.PutUint32(b[12:], cycle)
	}
	for i := range 3 * ringTRBs {
		if _, ok := e.Next(); ok {
			t.Fatalf("an event before it was written (%d)", i)
		}
		put(i, uint32(1^i/(2*ringTRBs)))
		if ev, ok := e.Next(); !ok || ev.Param != uint64(i) {
			t.Fatalf("event %d: %v %v", i, ev, ok)
		}
	}
	if e.DequeuePA() != 0x5000|1 {
		t.Errorf("dequeue pointer %#x", e.DequeuePA())
	}
}

func TestIsochContext(t *testing.T) {
	page := make([]byte, pageBytes)
	l := layout(32)
	for _, c := range []struct {
		name  string
		speed usb.Speed
		ep    usb.Endpoint
		want  [3]uint32 // words 0, 1 and 4
	}{
		{"full speed", usb.SpeedFull, speaker, [3]uint32{3 << 16, 1<<3 | 192<<16, 192 | 192<<16}},
		{"high speed, three packets", usb.SpeedHigh, usb.Endpoint{Address: 0x81, Attributes: 5, MaxPacket: 1024, More: 2, Interval: 1},
			[3]uint32{0, 5<<3 | 2<<8 | 1024<<16, 3072 | 3072<<16}},
		{"high speed, every ms", usb.SpeedHigh, usb.Endpoint{Address: 0x01, Attributes: 5, MaxPacket: 200, Interval: 4},
			[3]uint32{3 << 16, 1<<3 | 200<<16, 200 | 200<<16}},
	} {
		l.isochContext(page, 5, c.speed, c.ep, 0x7000)
		e := l.in(page, 6)
		if got := [3]uint32{le.Uint32(e), le.Uint32(e[4:]), le.Uint32(e[16:])}; got != c.want || le.Uint64(e[8:]) != 0x7001 {
			t.Errorf("%s: %#x, want %#x", c.name, got, c.want)
		}
	}
}
