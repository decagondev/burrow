package xhci

import (
	"strings"
	"sync"
	"testing"
	"time"

	"burrow/kernel/usb"
)

// fakeHC plays the controller for a Device's control transfers: every TRB
// a waiter is registered for gets the event answer(pa) gives (none: no
// event), and every command succeeds and is counted.
type fakeHC struct {
	h        *Controller
	d        *Device
	cmdBase  uint64
	answer   func(pa uint64) (code, residual int, ok bool)
	mu       sync.Mutex
	commands []int
	stop     chan struct{}
}

func newFakeHC(t *testing.T) *fakeHC {
	regs := make(mmio, 0x3000)
	page := func(pa uint64) []byte { return make([]byte, pageBytes) }
	h := &Controller{r: regs, opBase: 0x20, rtBase: 0x1000, dbBase: 0x2000, waits: map[uint64]chan TRB{},
		Warn: func(string, ...any) {}}
	h.cmd = NewRing(page(0x10000), 0x10000, trbNoOp)
	h.ev = NewEventRing(segment{page(0x11000), 0x11000})
	d := &Device{h: h, Slot: 1, mps0: 64, data: page(0x13000), dataPA: 0x13000, gone: make(chan struct{})}
	d.ep0 = NewRing(page(0x12000), 0x12000, trbNoOp)
	f := &fakeHC{h: h, d: d, cmdBase: 0x10000, stop: make(chan struct{})}
	go f.run()
	t.Cleanup(func() { close(f.stop) })
	return f
}

func (f *fakeHC) run() {
	answered := map[uint64]bool{}
	for {
		select {
		case <-f.stop:
			return
		case <-time.After(time.Millisecond):
		}
		f.h.wmu.Lock()
		var pas []uint64
		for pa := range f.h.waits {
			if !answered[pa] {
				pas = append(pas, pa)
			}
		}
		f.h.wmu.Unlock()
		for _, pa := range pas {
			if pa >= f.cmdBase && pa < f.cmdBase+pageBytes {
				answered[pa] = true
				typ := int(le.Uint32(f.h.cmd.segs[0].mem[pa-f.cmdBase+12:])>>ctlTypeSh) & 0x3F
				f.mu.Lock()
				f.commands = append(f.commands, typ)
				f.mu.Unlock()
				f.h.dispatch(TRB{Param: pa, Status: ccSuccess << statusCCSh, Control: evCommand << ctlTypeSh})
				continue
			}
			if code, residual, ok := f.answer(pa); ok {
				answered[pa] = true
				f.h.dispatch(TRB{Param: pa, Status: uint32(code)<<statusCCSh | uint32(residual),
					Control: evTransfer<<ctlTypeSh | 1<<ctlSlotSh})
			}
		}
	}
}

func getDescriptor8() usb.Setup {
	return usb.Setup{RequestType: 0x80, Request: 6, Value: 1 << 8, Length: 8}
}

// BUG-0080: a transaction error on the Setup stage is reported on the Setup
// TRB; it must end the transfer at once, named, with the endpoint reset.
func TestBug0080SetupStageErrorIsSeen(t *testing.T) {
	f := newFakeHC(t)
	// Every try's Setup TRB (each try pushes setup, data, status): since
	// BUG-0081 a lost setup is retried, so all of them fail here.
	f.answer = func(pa uint64) (int, int, bool) {
		return ccTransaction, 0, (pa-f.d.ep0.base())/trbBytes%3 == 0
	}
	start := time.Now()
	_, err := f.d.Control(getDescriptor8(), make([]byte, 8))
	if err == nil || !strings.Contains(err.Error(), "setup stage: completion code 4") {
		t.Fatalf("err %v", err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("took %v: the error was waited out", time.Since(start))
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.commands) == 0 || len(f.commands)%2 != 0 || f.commands[0] != cmdResetEP || f.commands[1] != cmdSetDequeue {
		t.Fatalf("commands %v, want Reset Endpoint and Set TR Dequeue after each try", f.commands)
	}
}

// A good transfer still returns its bytes, short packet and all, whichever
// of its data and status events the fake delivers first.
func TestBug0080ControlStillWorks(t *testing.T) {
	f := newFakeHC(t)
	copy(f.d.data, []byte{18, 1, 0, 2, 0, 0, 0, 64})
	data, status := f.d.ep0.base()+trbBytes, f.d.ep0.base()+2*trbBytes
	f.answer = func(pa uint64) (int, int, bool) {
		switch pa {
		case data:
			return ccShortPacket, 0, true
		case status:
			return ccSuccess, 0, true
		}
		return 0, 0, false
	}
	buf := make([]byte, 8)
	n, err := f.d.Control(getDescriptor8(), buf)
	if err != nil || n != 8 || buf[7] != 64 {
		t.Fatalf("n %d err %v buf %v", n, err, buf)
	}
}

// BUG-0081: a setup packet the bus lost (code 4) is sent again, and the
// transfer that follows it completes.
func TestBug0081LostSetupIsRetried(t *testing.T) {
	f := newFakeHC(t)
	copy(f.d.data, []byte{18, 1, 0, 2, 0, 0, 0, 64})
	first := f.d.ep0.base() // the first try's Setup TRB
	f.answer = func(pa uint64) (int, int, bool) {
		if pa == first {
			return ccTransaction, 0, true
		}
		switch (pa - f.d.ep0.base()) / trbBytes % 3 { // later tries: setup, data, status
		case 1:
			return ccShortPacket, 0, true
		case 2:
			return ccSuccess, 0, true
		}
		return 0, 0, false
	}
	buf := make([]byte, 8)
	n, err := f.d.Control(getDescriptor8(), buf)
	if err != nil || n != 8 || buf[7] != 64 {
		t.Fatalf("n %d err %v", n, err)
	}
}

// A stall is the device's answer: no retry.
func TestBug0081StallIsNotRetried(t *testing.T) {
	f := newFakeHC(t)
	tries := 0
	f.answer = func(pa uint64) (int, int, bool) {
		if (pa-f.d.ep0.base())/trbBytes%3 == 1 { // a data stage
			tries++
			return ccStall, 0, true
		}
		return 0, 0, false
	}
	if _, err := f.d.Control(getDescriptor8(), make([]byte, 8)); err == nil || tries != 1 {
		t.Fatalf("err %v after %d tries", err, tries)
	}
}
