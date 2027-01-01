package i915

import (
	"syscall"
	"testing"
	"time"

	"burrow/kernel/drm"
)

// TestContexts: iris's way to one: engines by class, one set of addresses
// for all its contexts.
func TestContexts(t *testing.T) {
	_, g, d, p := card(t)
	c := d.OpenRender()
	room := must(p, c, reqContextGet, contextParam{Param: paramSpace}).Value
	if room == 0 {
		t.Fatal("no number for the addresses")
	}
	type engines struct {
		Ext uint64
		E   [3][2]uint16
	}
	type setparam struct {
		extension
		Param contextParam
	}
	make := func(e engines) (uint32, error) {
		x := setparam{Param: contextParam{Size: 20, Param: paramEngines, Value: array(p, e)}}
		q := contextCreate{Flags: createExtended, Extensions: array(p, x)}
		err := ask(p, c, reqContextCreate, &q)
		return q.ID, err
	}
	if _, err := make(engines{E: [3][2]uint16{{1, 0}}}); err != syscall.ENOENT {
		t.Errorf("the copy engine: %v", err)
	}
	id, err := make(engines{E: [3][2]uint16{{0, 0}, {slotNone, slotNone}, {0, 0}}})
	if err != nil {
		t.Fatal(err)
	}
	must(p, c, reqContextSet, contextParam{ID: id, Param: paramSpace, Value: room})
	refused(p, c, reqContextSet, contextParam{ID: id, Param: paramSpace, Value: 99}, syscall.ENOENT)
	refused(p, c, reqContextSet, contextParam{ID: id, Param: paramPriority, Value: 1}, syscall.ENODEV)
	batch, data := p.buffer(c, 1), p.buffer(c, 1)
	p.fill(c, batch, storeWord32(0x20000, 7))
	for slot, want := range []error{nil, syscall.EINVAL, nil, syscall.EINVAL} {
		q := p.work(id, batch, 0x10000, data, 0x20000)
		q.Flags |= uint64(slot)
		if err := ask(p, c, reqExecbuffer, &q); err != want {
			t.Errorf("engine %d: %v, want %v", slot, err, want)
		}
	}
	refused(p, c, reqContextSet, contextParam{ID: id, Param: paramSpace, Value: room}, syscall.EINVAL) // it has worked
	must(p, c, reqWait, gemWait{Handle: data, Timeout: -1})

	// the context's addresses are context 0's: the buffer is there already
	g.placeMu.Lock()
	o := c.Object(data)
	n := len(boOf(o).places)
	o.Unref()
	g.placeMu.Unlock()
	must(p, c, reqExecbuffer, p.work(0, batch, 0x10000, data, 0x20000))
	g.placeMu.Lock()
	o = c.Object(data)
	if m := len(boOf(o).places); n != 1 || m != 1 {
		t.Errorf("in %d places, then %d", n, m)
	}
	o.Unref()
	g.placeMu.Unlock()
	must(p, c, reqSpaceDestroy, spaceControl{ID: uint32(room)})
	must(p, c, reqContextDestroy, contextDestroy{ID: id})
	refused(p, c, reqContextDestroy, contextDestroy{}, syscall.ENOENT)
	c.Close()
}

// TestAskingAbout: what iris asks when it starts.
func TestAskingAbout(t *testing.T) {
	_, _, d, p := card(t)
	c := d.OpenRender()
	param := func(n int32) uint32 {
		at := p.put([]byte{0xFF, 0xFF, 0xFF, 0xFF})
		must(p, c, reqGetparam, getparam{Param: n, Value: at})
		return le.Uint32(p.mem[at:])
	}
	for n, want := range map[int32]uint32{askChip: 0x3E9B, askRevision: 2, askSubslices: 3, askUnits: 24, askSliceMask: 1, askSubsliceMask: 7, askMapVersion: 4, askTicks: 3_000_000} {
		if got := param(n); got != want {
			t.Errorf("param %d: %d, want %d", n, got, want)
		}
	}
	refused(p, c, reqGetparam, getparam{Param: 1}, syscall.EINVAL)

	room := p.put(make([]byte, 128))
	items := array(p, queryItem{ID: queryTopology}, queryItem{ID: queryEngines, Length: 72, Data: room}, queryItem{ID: 4})
	must(p, c, reqQuery, query{Count: 3, Items: items})
	length := func(i uint64) int32 { return int32(le.Uint32(p.mem[items+i*24+8:])) }
	if length(0) != 32 || length(1) != 72 || length(2) != -int32(syscall.EINVAL) || le.Uint32(p.mem[room:]) != 1 {
		t.Errorf("lengths %d, %d, %d; %d engines", length(0), length(1), length(2), le.Uint32(p.mem[room:]))
	}
	if b := readShape(d.Driver().(*GPU).regs).topology(); b[16] != 1 || b[17] != 7 || b[20] != 0xFF || b[23] != 0 {
		t.Errorf("topology % x", b)
	}
	if a := must(p, c, reqGetAperture, gemAperture{}); a.Size != 4<<30 {
		t.Errorf("aperture %#x", a.Size)
	}
	must(p, c, reqReadRegister, readRegister{Offset: regTime | 1})
	refused(p, c, reqReadRegister, readRegister{Offset: 0x2000}, syscall.EINVAL)
	c.Close()
}

func TestBufferRequests(t *testing.T) {
	_, _, d, p := card(t)
	c := d.OpenRender()
	h := p.buffer(c, 1)
	must(p, c, reqSetTiling, gemTiling{Handle: h, Mode: 2, Stride: 256})
	if q := must(p, c, reqGetTiling, gemGetTiling{Handle: h}); q.Mode != 2 || q.Swizzle != 0 {
		t.Errorf("%+v", q)
	}
	refused(p, c, reqSetTiling, gemTiling{Handle: h, Mode: 1, Stride: 100}, syscall.EINVAL)
	must(p, c, reqSetCaching, gemCaching{Handle: h})
	if q := must(p, c, reqGetCaching, gemCaching{Handle: h, Caching: 9}); q.Caching != 0 {
		t.Errorf("%+v", q)
	}
	if q := must(p, c, reqMadvise, gemMadvise{Handle: h, Advice: 1}); q.Retained != 1 {
		t.Errorf("%+v", q)
	}
	if q := must(p, c, reqMapOffset, gemMapOffset{Handle: h, Flags: mapWB}); q.Offset == 0 {
		t.Error("no offset")
	}
	refused(p, c, reqMapOffset, gemMapOffset{Handle: h}, syscall.ENODEV)

	refused(p, c, reqUserMemory, gemUserMemory{}, syscall.EINVAL) // how Mesa asks whether it is there
	refused(p, c, reqUserMemory, gemUserMemory{At: 0x1000, Size: 4096}, syscall.EFAULT)
	u := must(p, c, reqUserMemory, gemUserMemory{At: pinnedAt, Size: 8192, Flags: userProbe}).Handle
	batch := p.buffer(c, 1)
	p.fill(c, batch, storeWord32(0x20000, 7))
	must(p, c, reqExecbuffer, p.work(0, batch, 0x10000, u, 0x20000))
	must(p, c, reqWait, gemWait{Handle: u, Timeout: -1})
	must(p, c, 0x09, drm.GemClose{Handle: u})
	c.Close()
	for range 1000 { // the work's own hold ends a moment after its fence
		if p.pins.Load() == 0 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Errorf("%d pins left", p.pins.Load())
}
