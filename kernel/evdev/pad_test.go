package evdev

import (
	"encoding/binary"
	"syscall"
	"testing"
	"time"

	"burrow/kernel/driver"
)

func testClock() time.Duration { return 1500 * time.Millisecond }

type fakeRegistry struct{ added, removed []*Pad }

func (r *fakeRegistry) Add(p *Pad) string { r.added = append(r.added, p); return "input7" }
func (r *fakeRegistry) Remove(p *Pad)     { r.removed = append(r.removed, p) }

func padInfo() driver.PadInfo {
	return driver.PadInfo{Name: "test pad", Bus: 3, Vendor: 0x1234, Product: 0x5678, Version: 0x111,
		Keys: []uint16{btnGamepad + 1, btnGamepad}, // BTN_EAST before BTN_SOUTH: sorted on the way in
		Abs:  []driver.Axis{{Code: 1, Min: -100, Max: 100}, {Code: 0, Min: 0, Max: 255, Flat: 15}}}
}

// readAll takes every queued event from a handle without blocking.
func queued(t *testing.T, poll func() (int16, <-chan struct{}), read func([]byte) (int, error), size int) []byte {
	t.Helper()
	var out []byte
	for {
		if ev, _ := poll(); ev&1 == 0 {
			return out
		}
		b := make([]byte, 64*size)
		n, err := read(b)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, b[:n]...)
	}
}

func TestPadPacketsAndIoctls(t *testing.T) {
	p := NewPad(testClock, padInfo())
	d, _ := p.Open()
	h := d.(*handle)
	p.Feed(EvKey, btnGamepad, 1)
	p.Feed(EvAbs, 0, 255)
	if ev, _ := h.Poll(); ev != 0 {
		t.Fatal("events before SYN_REPORT reached a reader")
	}
	p.Feed(EvSyn, SynReport, 0)
	got := queued(t, h.Poll, h.Read, EventSize)
	if len(got) != 3*EventSize || binary.LittleEndian.Uint16(got[18:]) != btnGamepad {
		t.Fatalf("got %d bytes of events, first code %#x", len(got), binary.LittleEndian.Uint16(got[18:]))
	}
	var id [8]byte
	out := func(_ uint64, b []byte) error { copy(id[:], b); return nil }
	if _, err := h.Ioctl(eviocgid, 0, nil, out); err != nil || binary.LittleEndian.Uint16(id[6:]) != 0x111 {
		t.Fatalf("EVIOCGID version %#x, err %v", binary.LittleEndian.Uint16(id[6:]), err)
	}
	var abs [24]byte
	if _, err := h.Ioctl(0x80184540, 0, nil, func(_ uint64, b []byte) error { copy(abs[:], b); return nil }); err != nil {
		t.Fatal(err) // EVIOCGABS(ABS_X)
	}
	if v, mx, flat := int32(binary.LittleEndian.Uint32(abs[:])), binary.LittleEndian.Uint32(abs[8:]), binary.LittleEndian.Uint32(abs[16:]); v != 255 || mx != 255 || flat != 15 {
		t.Fatalf("EVIOCGABS: value %d max %d flat %d", v, mx, flat)
	}
	p.Remove()
	if _, err := h.Read(make([]byte, EventSize)); err != syscall.ENODEV {
		t.Fatalf("a removed pad read %v, want ENODEV", err)
	}
}

func TestJoydev(t *testing.T) {
	p := NewPad(testClock, padInfo())
	j := p.Joydev()
	if j == nil {
		t.Fatal("a gamepad has no joydev view")
	}
	d, _ := j.Open()
	p.Feed(EvKey, btnGamepad+1, 1) // held at the first read: its INIT event says so
	h := d.(*jsHandle)
	init := queued(t, h.Poll, h.Read, jsEventSize)
	if len(init) != 5*jsEventSize || init[4*jsEventSize+6] != jsEventButton {
		t.Fatalf("%d bytes of events, want 4 INIT events then the press", len(init))
	}
	if init[6] != jsEventButton|jsEventInit || init[7] != 0 || init[4] != 0 || init[8+4] != 1 {
		t.Fatalf("INIT buttons: % x", init[:16])
	}
	p.Feed(EvAbs, 0, 255)
	p.Feed(EvAbs, 1, -100)
	p.Feed(EvSyn, SynReport, 0)
	ev := queued(t, h.Poll, h.Read, jsEventSize)
	x, y := int16(binary.LittleEndian.Uint16(ev[4:])), int16(binary.LittleEndian.Uint16(ev[12:]))
	if len(ev) != 2*jsEventSize || ev[6] != jsEventAxis || ev[7] != 0 || x != jsAxisRange || y != -jsAxisRange {
		t.Fatalf("axis events % x (x %d y %d)", ev, x, y)
	}
	if ms := binary.LittleEndian.Uint32(ev); ms != 1500 {
		t.Fatalf("time %d ms, want 1500", ms)
	}
	var n [1]byte
	h.Ioctl(jsiocgbuttons, 0, nil, func(_ uint64, b []byte) error { copy(n[:], b); return nil })
	if n[0] != 2 {
		t.Fatalf("JSIOCGBUTTONS %d", n[0])
	}
	if NewPad(testClock, driver.PadInfo{Name: "mouse", Keys: []uint16{0x110}, Rels: []uint16{0, 1}}).Joydev() != nil {
		t.Fatal("a mouse got a joydev view")
	}
}

func TestUInput(t *testing.T) {
	reg := &fakeRegistry{}
	d, _ := NewUInput(reg, testClock).Open()
	u := d.(*uiHandle)
	none := func(uint64, []byte) error { return nil }
	for _, k := range []uint16{btnGamepad, btnGamepad + 1} {
		u.Ioctl(uiSetKeyBit, uint64(k), none, none)
	}
	u.Ioctl(uiSetAbsBit, 0, none, none)
	setup := make([]byte, uiSetupBytes)
	binary.LittleEndian.PutUint16(setup[2:], 0x45e)
	copy(setup[8:], "uinput pad")
	u.Ioctl(uiDevSetup, 0, func(_ uint64, b []byte) error { copy(b, setup); return nil }, none)
	abs := make([]byte, uiAbsBytes)
	binary.LittleEndian.PutUint32(abs[8:], uint32(0xFFFF8000)) // min -32768
	binary.LittleEndian.PutUint32(abs[12:], 32767)
	u.Ioctl(uiAbsSetup, 0, func(_ uint64, b []byte) error { copy(b, abs); return nil }, none)
	if _, err := u.Ioctl(uiDevCreate, 0, none, none); err != nil || len(reg.added) != 1 {
		t.Fatalf("create: %v, %d added", err, len(reg.added))
	}
	p := reg.added[0]
	if p.Name() != "uinput pad" || p.id.vendor != 0x45e || len(p.id.keys) != 2 || p.id.abs[0].min != -32768 {
		t.Fatalf("made %+v", p.id)
	}
	var sys [16]byte
	if n, err := u.Ioctl(uiSysNameNr|16<<16, 0, none, func(_ uint64, b []byte) error { copy(sys[:], b); return nil }); err != nil || cString(sys[:n]) != "input7" {
		t.Fatalf("UI_GET_SYSNAME: %q %v", sys, err)
	}
	r, _ := p.Open()
	ev := append(event(0, EvKey, btnGamepad, 1), event(0, EvSyn, SynReport, 0)...)
	if n, err := u.Write(ev); n != len(ev) || err != nil {
		t.Fatalf("write %d %v", n, err)
	}
	if got := queued(t, r.(*handle).Poll, r.(*handle).Read, EventSize); len(got) != 2*EventSize {
		t.Fatalf("read back %d bytes", len(got))
	}
	u.Close()
	if len(reg.removed) != 1 {
		t.Fatal("the last close did not remove the device")
	}
}
