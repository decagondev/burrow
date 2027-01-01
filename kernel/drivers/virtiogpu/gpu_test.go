package virtiogpu

import (
	"slices"
	"sync"
	"testing"
	"time"

	"burrow/kernel/drm"
	"burrow/kernel/virtio"
	"burrow/kernel/virtio/virtiotest"
)

// resource is a picture as the fake device keeps it.
type resource struct {
	w, h    int
	backing []run
	copy    []byte // what it was last given
}

// fakeGPU is QEMU's side: one window, and its cursor.
type fakeGPU struct {
	*virtiotest.Device
	g *GPU

	mu       sync.Mutex
	pictures map[uint32]*resource
	window   [2]uint32
	scanout  uint32 // the picture shown
	flushed  []drm.Rect
	cursor   uint32
	cursorAt [2]int32
	refuse   uint32 // a command to answer with an error
	shown    []byte // the window's pixels at the last flush
	longest  int    // the longest request, in bytes

	contexts map[uint32]map[uint32]bool // the resources each reaches
	streams  [][]byte
	hold     bool // work is not done until release
	held     []func()
}

func newFake(t *testing.T) *fakeGPU { t.Helper(); return newFakeWith(t, featEDID|featIndirect) }

func newFakeWith(t *testing.T, features uint64) *fakeGPU {
	t.Helper()
	f := &fakeGPU{Device: virtiotest.New(features, 64), contexts: map[uint32]map[uint32]bool{}, pictures: map[uint32]*resource{}, window: [2]uint32{32, 16}}
	le.PutUint32(f.Config.B[cfgScanouts:], 1)
	f.OnKick = f.serve
	g, err := New(f.Virtio(), f.Mem.Page)
	if err != nil {
		t.Fatal(err)
	}
	f.g = g
	return f
}

// serve answers every command: its one descriptor names a table.
func (f *fakeGPU) serve(qi uint16) {
	f.mu.Lock()
	heads, chains := f.Take(qi)
	for i, c := range chains {
		var req []byte
		table := f.Mem.At(c[0].Addr, int(c[0].Len))
		for ; le.Uint16(table[12:])&descWrite == 0; table = table[descBytes:] {
			req = append(req, f.Mem.At(le.Uint64(table), int(le.Uint32(table[8:])))...)
		}
		f.longest = max(f.longest, len(req))
		answer := f.Mem.At(le.Uint64(table), int(le.Uint32(table[8:])))
		le.PutUint32(answer, f.run(req, answer[headerBytes:]))
		if f.hold && le.Uint32(req[4:])&flagFence != 0 {
			f.held = append(f.held, func() { f.Use(qi, heads[i], uint32(len(answer))) })
			continue
		}
		f.Use(qi, heads[i], uint32(len(answer)))
	}
	f.mu.Unlock()
	f.interrupt(virtio.ISRQueue)
}

func (f *fakeGPU) interrupt(why uint8) {
	f.ISR.W8(0, why)
	f.g.Interrupt()
}

func (f *fakeGPU) run(req, out []byte) uint32 {
	typ, b := le.Uint32(req), req[headerBytes:]
	u := func(i int) uint32 { return le.Uint32(b[i*4:]) }
	r := func() drm.Rect { return drm.Rect{X: int(u(0)), Y: int(u(1)), W: int(u(2)), H: int(u(3))} }
	if typ == f.refuse {
		return respErr
	}
	switch typ {
	case cmdDisplayInfo:
		le.PutUint32(out[8:], f.window[0])
		le.PutUint32(out[12:], f.window[1])
		le.PutUint32(out[16:], 1)
	case cmdGetEDID:
		le.PutUint32(out, edidMax) // QEMU's padding
		out[8] = 0xED
	case cmdCreate2D:
		f.pictures[u(0)] = &resource{w: int(u(2)), h: int(u(3)), copy: make([]byte, u(2)*u(3)*4)}
	case cmdAttachBacking:
		for i := range int(u(1)) {
			e := b[8+i*16:]
			f.pictures[u(0)].backing = append(f.pictures[u(0)].backing, run{le.Uint64(e), le.Uint32(e[8:])})
		}
	case cmdUnref:
		delete(f.pictures, u(0))
	case cmdTransfer2D:
		f.upload(f.pictures[u(6)], r(), int(le.Uint64(b[16:])))
	case cmdSetScanout:
		f.scanout = u(5)
	case cmdFlush:
		f.flushed = append(f.flushed, r())
		if p := f.pictures[u(4)]; p != nil && u(4) == f.scanout {
			f.shown = slices.Clone(p.copy)
		}
	case cmdUpdateCursor, cmdMoveCursor:
		f.cursorAt = [2]int32{int32(u(1)), int32(u(2))}
		f.cursor = u(4)
	default:
		return f.run3D(typ, le.Uint32(req[contextAt:]), b, out)
	}
	return respOK
}

// upload copies r of p from its backing, which starts at offset for r.
func (f *fakeGPU) upload(p *resource, r drm.Rect, offset int) {
	for y := range r.H {
		for x := range r.W * 4 {
			at := offset + y*p.w*4 + x
			for _, m := range p.backing {
				if at < int(m.bytes) {
					p.copy[(r.Y+y)*p.w*4+r.X*4+x] = f.Mem.At(m.pa+uint64(at), 1)[0]
					break
				}
				at -= int(m.bytes)
			}
		}
	}
}

// pages is a buffer of the fake's memory.
type pages struct {
	pa  []uint64
	mem [][]byte
}

func (f *fakeGPU) buffer(n int) *pages {
	p := &pages{}
	for range n {
		pa, mem, _ := f.Mem.Page()
		p.pa, p.mem = append(p.pa, pa), append(p.mem, mem)
	}
	return p
}
func (p *pages) at(b []byte, off int64, do func(mem, b []byte) int) (int, error) {
	n := 0
	for n < len(b) {
		at := int(off) + n
		n += do(p.mem[at/pageBytes][at%pageBytes:], b[n:])
	}
	return n, nil
}
func (p *pages) ReadAt(b []byte, off int64) (int, error) {
	return p.at(b, off, func(m, b []byte) int { return copy(b, m) })
}
func (p *pages) WriteAt(b []byte, off int64) (int, error) {
	return p.at(b, off, func(m, b []byte) int { return copy(m, b) })
}
func (p *pages) Frames() ([]uint64, error) { return p.pa, nil }
func (*pages) Release()                    {}

// picture is a framebuffer of w x h filled with fill, told to the driver.
func (f *fakeGPU) picture(t *testing.T, w, h int, fill byte) *drm.Framebuffer {
	t.Helper()
	n := (w*h*4 + pageBytes - 1) / pageBytes
	mem := f.buffer(n)
	for _, m := range mem.mem {
		for i := range m {
			m[i] = fill
		}
	}
	o := &drm.Object{Bytes: int64(n * pageBytes), Mem: mem}
	q := &drm.ModeFbCmd2{Width: uint32(w), Height: uint32(h), Pixel_format: drm.FormatXrgb8888}
	q.Pitches[0] = uint32(w * 4)
	if err := f.g.Prepare(o, q); err != nil {
		t.Fatal(err)
	}
	return &drm.Framebuffer{Width: w, Height: h, Format: drm.FormatXrgb8888, Pitch: w * 4, Object: o}
}

func TestWindowIsAMonitor(t *testing.T) {
	f := newFake(t)
	m := f.g.outputs[0].Monitor()
	if !m.Connected || m.Modes[0].String() != "32x16 at 60 Hz" || len(m.Modes) != len(sizes)+1 || len(m.EDID) != 128 || m.EDID[0] != 0xED {
		t.Errorf("%+v", m)
	}
	changed := make(chan drm.Monitor, 1)
	f.g.SetChanged(func() { changed <- f.g.outputs[0].Monitor() })
	f.mu.Lock()
	f.window = [2]uint32{1280, 720}
	f.mu.Unlock()
	f.Config.W32(cfgEventsRead, eventDisplay)
	f.interrupt(virtio.ISRConfig)
	select {
	case m := <-changed:
		if m.Modes[0].Hdisplay != 1280 || len(m.Modes) != len(sizes) { // 1280x720 is there once
			t.Errorf("%+v", m.Modes)
		}
	case <-time.After(5 * time.Second):
		t.Error("nobody was told")
	}
}

func TestShow(t *testing.T) {
	f := newFake(t)
	o := f.g.outputs[0]
	one, two := f.picture(t, 32, 16, 0x11), f.picture(t, 32, 16, 0x22)
	all := drm.Rect{W: 32, H: 16}
	show := func(fb *drm.Framebuffer, dirty ...drm.Rect) {
		t.Helper()
		f.mu.Lock()
		f.flushed = nil
		f.mu.Unlock()
		if err := o.Show(drm.Frame{On: true, FB: fb, Src: all, Fresh: true, Dirty: dirty}); err != nil {
			t.Fatal(err)
		}
	}
	show(one)
	if f.shown[0] != 0x11 || !slices.Equal(f.flushed, []drm.Rect{all}) {
		t.Errorf("shown %#x, flushed %v", f.shown[0], f.flushed)
	}
	show(two, drm.Rect{W: 1, H: 1}) // another picture: all of it is new
	if f.shown[16*32*4-1] != 0x22 {
		t.Error("only a corner of a new picture was shown")
	}
	for i := range two.Object.Mem.(*pages).mem[0] {
		two.Object.Mem.(*pages).mem[0][i] = 0x33
	}
	show(two, drm.Rect{X: 4, Y: 2, W: 2, H: 3}, drm.Rect{X: 30, Y: 15, W: 9, H: 9}, drm.Rect{X: 40, Y: 0, W: 1, H: 1})
	px := func(x, y int) byte { return f.shown[(y*32+x)*4] }
	if px(4, 2) != 0x33 || px(5, 4) != 0x33 || px(6, 2) != 0x22 || px(4, 5) != 0x22 || px(31, 15) != 0x33 || len(f.flushed) != 2 {
		t.Errorf("the changed parts are wrong; flushed %v", f.flushed)
	}
	f.g.Forget(one.Object)
	if len(f.pictures) != 1 {
		t.Errorf("%d pictures at the device", len(f.pictures))
	}
}

// A buffer in thousands of pieces is told in one command of many pages.
func TestScatteredBuffer(t *testing.T) {
	f := newFake(t)
	mem := f.buffer(600)
	for i := range 300 { // no two neighbours
		mem.pa[i] = mem.pa[i*2]
	}
	mem.pa = mem.pa[:300]
	o := &drm.Object{Bytes: 300 * pageBytes, Mem: mem}
	q := &drm.ModeFbCmd2{Width: 1024, Height: 300, Pixel_format: drm.FormatXrgb8888}
	q.Pitches[0] = 4096
	if err := f.g.Prepare(o, q); err != nil {
		t.Fatal(err)
	}
	if p := f.pictures[o.Priv.(*picture).id]; len(p.backing) != 300 || p.h != 300 || f.longest < 300*16 {
		t.Errorf("%d pieces, %d rows, a command of %d bytes", len(p.backing), p.h, f.longest)
	}
	q.Pitches[0] = 2048
	if f.g.Prepare(o, q) == nil {
		t.Error("the same buffer in other rows was taken")
	}
}

func TestRefusedPictureIsForgotten(t *testing.T) {
	f := newFake(t)
	f.refuse = cmdAttachBacking
	o := &drm.Object{Bytes: pageBytes, Mem: f.buffer(1)}
	q := &drm.ModeFbCmd2{Width: 32, Height: 32, Pixel_format: drm.FormatXrgb8888}
	q.Pitches[0] = 128
	if f.g.Prepare(o, q) == nil || o.Priv != nil || len(f.pictures) != 0 {
		t.Errorf("%d pictures left, %v", len(f.pictures), o.Priv)
	}
}

func TestCursorAndConsole(t *testing.T) {
	f := newFake(t)
	pa, screen, _ := f.Mem.Page()
	screen[0] = 0x77
	f.g.Console(pa, 32, 16, 128)
	f.g.Refresh() // before a program had the screen: nothing
	if len(f.pictures) != 0 {
		t.Error("the console became a picture at once")
	}
	o := f.g.outputs[0]
	frame := drm.Frame{On: true, FB: f.picture(t, 32, 16, 0x11), Src: drm.Rect{W: 32, H: 16}, Fresh: true,
		Cursor: f.picture(t, 16, 16, 0x44), CursorFresh: true, CursorX: 3, CursorY: -2, HotX: 1}
	settled := func(ok func() bool) bool { // the cursor's queue answers on its own
		for range 500 {
			f.mu.Lock()
			yes := ok()
			f.mu.Unlock()
			if yes {
				return true
			}
			time.Sleep(time.Millisecond)
		}
		return false
	}
	o.Show(frame)
	if !settled(func() bool { return f.cursor != 0 && f.cursorAt == [2]int32{4, -2} }) {
		t.Errorf("cursor %d at %v", f.cursor, f.cursorAt)
	}
	pic := f.pictures[f.cursor]
	if pic.w != 64 || pic.copy[15*4] != 0x44 || pic.copy[16*4] != 0 || pic.copy[16*64*4] != 0 {
		t.Error("a small cursor is not in the corner of a clear one")
	}
	frame.Fresh, frame.CursorFresh, frame.CursorX = false, false, 9
	o.Show(frame)
	if !settled(func() bool { return f.cursor != 0 && f.cursorAt[0] == 10 }) {
		t.Errorf("moved to %v", f.cursorAt)
	}

	o.Release()
	if !settled(func() bool { return f.cursor == 0 }) || f.shown[0] != 0x77 {
		t.Errorf("after the program: cursor %d, pixel %#x", f.cursor, f.shown[0])
	}
	screen[0] = 0x78
	f.g.Refresh()
	if f.shown[0] != 0x78 {
		t.Error("what the console drew is not seen")
	}
}
