package i915

import (
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"burrow/kernel/drm"
)

// The structs are as long as Linux's headers say.
func TestRequestSizes(t *testing.T) {
	for _, c := range []struct {
		name      string
		got, want uintptr
	}{
		{"getparam", unsafe.Sizeof(getparam{}), 16}, {"create", unsafe.Sizeof(gemCreate{}), 16}, {"mmap_offset", unsafe.Sizeof(gemMapOffset{}), 32},
		{"set_tiling", unsafe.Sizeof(gemTiling{}), 16}, {"wait", unsafe.Sizeof(gemWait{}), 16}, {"userptr", unsafe.Sizeof(gemUserMemory{}), 24},
		{"context_create_ext", unsafe.Sizeof(contextCreate{}), 16}, {"context_param", unsafe.Sizeof(contextParam{}), 24}, {"extension", unsafe.Sizeof(extension{}), 32},
		{"vm_control", unsafe.Sizeof(spaceControl{}), 16}, {"reset_stats", unsafe.Sizeof(resetStats{}), 24}, {"query_item", unsafe.Sizeof(queryItem{}), 24},
		{"execbuffer2", unsafe.Sizeof(execbuffer{}), 64}, {"exec_object2", unsafe.Sizeof(execObject{}), 56}, {"query", unsafe.Sizeof(query{}), 16},
	} {
		if c.got != c.want {
			t.Errorf("%s: %d bytes, want %d", c.name, c.got, c.want)
		}
	}
}

// TestWork: a program's batch writes where it says, and a buffer may move,
// go and have another come to its place.
func TestWork(t *testing.T) {
	_, g, d, p := card(t)
	c := d.OpenRender()
	batch, data := p.buffer(c, 1), p.buffer(c, 2)
	const at, dataAt = 0x10_0000, 0xFFFF_8000_0000_0000 // the upper half, as programs write it
	p.fill(c, batch, storeWord32(dataAt&(1<<48-1)+4096, 77))
	must(p, c, reqExecbuffer, p.work(0, batch, at, data, dataAt))
	must(p, c, reqWait, gemWait{Handle: data, Timeout: -1})
	o := c.Object(data)
	b := make([]byte, 4)
	o.Mem.ReadAt(b, 4096)
	o.Unref()
	if le.Uint32(b) != 77 {
		t.Errorf("the batch wrote %d", le.Uint32(b))
	}

	// another buffer at the same address, after the first is closed
	must(p, c, 0x09, drm.GemClose{Handle: data})
	other := p.buffer(c, 2)
	p.fill(c, batch, storeWord32(dataAt&(1<<48-1), 88))
	must(p, c, reqExecbuffer, p.work(0, batch, at, other, dataAt))
	must(p, c, reqSetDomain, gemSetDomain{Handle: other, Read: domainCPU, Write: domainCPU})
	if v := p.read(c, other); v != 88 {
		t.Errorf("the second buffer has %d", v)
	}
	if b := must(p, c, reqBusy, gemBusy{Handle: other}); b.Busy != 0 {
		t.Errorf("busy %#x", b.Busy)
	}

	// and moved over the batch's own place, which moves too
	p.fill(c, batch, storeWord32(at, 99))
	must(p, c, reqExecbuffer, p.work(0, batch, 0x20_0000, other, at))
	must(p, c, reqWait, gemWait{Handle: other, Timeout: -1})
	if v := p.read(c, other); v != 99 {
		t.Errorf("moved, it has %d", v)
	}
	c.Close()
	g.settled(t)
}

// settled waits until nothing of any program is left.
func (g *GPU) settled(t *testing.T) {
	t.Helper()
	for range 500 {
		g.table.mu.Lock()
		n := 0
		for _, l := range g.table.free {
			n += len(l)
		}
		g.table.mu.Unlock()
		if n >= 2 && runtime.NumGoroutine() < 20 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Error("a program's context was never given back")
}

// TestWorkRefused: what Linux says to what is wrong.
func TestWorkRefused(t *testing.T) {
	_, _, d, p := card(t)
	c := d.OpenRender()
	batch, data := p.buffer(c, 1), p.buffer(c, 1)
	p.fill(c, batch)
	good := func() execbuffer { return p.work(0, batch, 0x10000, data, 0x20000) }
	for _, x := range []struct {
		change func(q *execbuffer)
		want   error
	}{
		{func(q *execbuffer) { q.Count = 0 }, syscall.EINVAL},
		{func(q *execbuffer) { q.Flags |= execSecure }, syscall.EPERM},
		{func(q *execbuffer) { q.Flags |= 1 << 30 }, syscall.EINVAL},
		{func(q *execbuffer) { q.Flags |= 3 }, syscall.EINVAL}, // the copy engine
		{func(q *execbuffer) { q.Start = 4 }, syscall.EINVAL},
		{func(q *execbuffer) { q.Start = pageBytes }, syscall.EINVAL},
		{func(q *execbuffer) { q.Context = 9 }, syscall.ENOENT},
		{func(q *execbuffer) { q.Objects = 1 << 40 }, syscall.EFAULT},
		{func(q *execbuffer) { q.Fences = 8 }, syscall.EINVAL},
		{func(q *execbuffer) {
			q.Flags, q.Fences, q.CountFences = q.Flags|execFences, array(p, execFence{5, fenceWait}), 1
		}, syscall.ENOENT},
		{func(q *execbuffer) { // two in one place
			*q = p.work(0, batch, 0x10000, data, 0x10000)
		}, syscall.ENOSPC},
		{func(q *execbuffer) { *q = p.work(0, batch, 0x10000, batch, 0x20000) }, syscall.EINVAL},
		{func(q *execbuffer) { *q = p.work(0, batch, 1<<47, data, 0x20000) }, syscall.EINVAL}, // not canonical
		{func(q *execbuffer) { *q = p.work(0, batch, 0x10000, 77, 0x20000) }, syscall.ENOENT},
	} {
		q := good()
		x.change(&q)
		refused(p, c, reqExecbuffer, q, x.want)
	}
	must(p, c, reqExecbuffer, good())
	c.Close()
}

// TestBroken: a context whose work never ends is lost, and says so; another
// of the same program goes on, and so does one that wants to.
func TestBroken(t *testing.T) {
	_, _, d, p := card(t)
	c := d.OpenRender()
	batch, data := p.buffer(c, 1), p.buffer(c, 1)
	const at, dataAt = 0x10000, 0x20000
	lost, other := must(p, c, reqContextCreate, contextCreate{}).ID, must(p, c, reqContextCreate, contextCreate{}).ID
	must(p, c, reqContextSet, contextParam{ID: lost, Param: paramRecoverable})
	loop := func(ctx uint32) {
		p.fill(c, batch, jumpTo(at))
		must(p, c, reqExecbuffer, p.work(ctx, batch, at, data, dataAt))
		must(p, c, reqWait, gemWait{Handle: data, Timeout: -1})
	}
	loop(lost)
	p.fill(c, batch, storeWord32(dataAt, 5))
	refused(p, c, reqExecbuffer, p.work(lost, batch, at, data, dataAt), syscall.EIO)
	if s := must(p, c, reqResetStats, resetStats{ID: lost}); s.Guilty != 1 {
		t.Errorf("%+v", s)
	}
	must(p, c, reqContextDestroy, contextDestroy{ID: lost})
	loop(other)
	p.fill(c, batch, storeWord32(dataAt, 6))
	must(p, c, reqExecbuffer, p.work(other, batch, at, data, dataAt))
	must(p, c, reqWait, gemWait{Handle: data, Timeout: -1})
	if v := p.read(c, data); v != 6 {
		t.Errorf("after the reset: %d", v)
	}
	if s := must(p, c, reqResetStats, resetStats{ID: other}); s.Guilty != 1 {
		t.Errorf("%+v", s)
	}
	c.Close()
}

// TestFences: sync objects and a sync file go with the work.
func TestFences(t *testing.T) {
	_, _, d, p := card(t)
	c := d.OpenRender()
	batch, data := p.buffer(c, 1), p.buffer(c, 1)
	p.fill(c, batch, storeWord32(0x20000, 1))
	s := must(p, c, 0xBF, drm.SyncobjCreate{}).Handle
	q := p.work(0, batch, 0x10000, data, 0x20000)
	q.Flags |= execFences | execFenceOut
	q.Fences, q.CountFences = array(p, execFence{s, fenceWait}), 1
	refused(p, c, reqExecbuffer, q, syscall.EINVAL) // nothing in it yet
	q.Fences = array(p, execFence{s, fenceSignal})
	q = must(p, c, reqExecbuffer, q)
	fs, err := drm.FencesOf(int32(q.FenceFD>>32), p)
	if err != nil || len(fs) != 1 {
		t.Fatalf("%v, %v", fs, err)
	}
	held, there := c.Syncobj(s).Find(0)
	if !there || len(held) > 1 || len(held) == 1 && held[0] != fs[0] {
		t.Errorf("the sync object has %v", held)
	}
	q.Flags = execFirst | execFences | execFenceIn
	q.FenceFD >>= 32
	q.Fences = array(p, execFence{s, fenceWait | fenceSignal})
	must(p, c, reqExecbuffer, q)
	must(p, c, reqWait, gemWait{Handle: data, Timeout: int64(time.Second)})
	c.Close()
}
