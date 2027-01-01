package drm

// fake_test.go - a graphics device, a program and its memory for the tests.

import (
	"errors"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"burrow/kernel/fs/devfs"
)

type fakeMem struct {
	b        []byte
	released bool
}

func (m *fakeMem) ReadAt(p []byte, off int64) (int, error)  { return copy(p, m.b[off:]), nil }
func (m *fakeMem) WriteAt(p []byte, off int64) (int, error) { return copy(m.b[off:], p), nil }
func (m *fakeMem) Frames() ([]uint64, error)                { return make([]uint64, len(m.b)/pageBytes), nil }
func (m *fakeMem) Release()                                 { m.released = true }

// fakeDriver is a card with one screen of 640 x 480 and a cursor.
type fakeDriver struct {
	mu       sync.Mutex
	shown    []Frame
	released int
	held     *[]bool // what the console was told
	early    bool    // given back before the console drew
	forgot   int
	info     Info
}

func (d *fakeDriver) Info() Info {
	i := d.info
	i.Name, i.Desc, i.Date, i.Unique = "fake", "a fake card", "0", "pci:0000:00:02.0"
	i.Bus = Bus{Path: "pci0000:00/0000:00:02.0", Subsystem: "pci", Vendor: 0x8086}
	i.Render, i.Modifiers, i.Cursor = true, true, [2]int{64, 64}
	return i
}
func (d *fakeDriver) Outputs() []Output                  { return []Output{d} }
func (d *fakeDriver) Prepare(*Object, *ModeFbCmd2) error { return nil }
func (d *fakeDriver) Forget(*Object)                     { d.mu.Lock(); d.forgot++; d.mu.Unlock() }
func (d *fakeDriver) Kind() (uint32, uint32)             { return ModeConnectorVirtual, ModeEncoderVirtual }
func (d *fakeDriver) Monitor() Monitor {
	return Monitor{Connected: true, Modes: []ModeInfo{NewMode(640, 480, 60, true), NewMode(320, 240, 60, false)}, EDID: []byte{1, 2, 3}}
}
func (d *fakeDriver) Formats() ([]uint32, []uint32) {
	return []uint32{FormatXrgb8888}, []uint32{FormatArgb8888}
}
func (d *fakeDriver) ModeOK(m *ModeInfo) bool { return m.Hdisplay <= 640 }
func (d *fakeDriver) Show(f Frame) error {
	d.mu.Lock()
	d.shown = append(d.shown, f)
	d.mu.Unlock()
	return nil
}
func (d *fakeDriver) Release() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.released++
	h := *d.held
	d.early = d.early || len(h) == 0 || h[len(h)-1]
}
func (d *fakeDriver) last() Frame {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.shown) == 0 {
		return Frame{}
	}
	return d.shown[len(d.shown)-1]
}
func (d *fakeDriver) count() int { d.mu.Lock(); defer d.mu.Unlock(); return len(d.shown) }

// program is a devfs.Caller: an address is a place in its memory.
type program struct {
	t    *testing.T
	mem  [1 << 16]byte
	top  uint64
	fds  map[int32]devfs.Device
	next int32
	root bool
	sig  chan struct{}
}

func newProgram(t *testing.T) *program {
	return &program{t: t, top: 64, fds: map[int32]devfs.Device{}, next: 3, sig: make(chan struct{})}
}

func (p *program) In(va uint64, b []byte) error {
	if va == 0 || va+uint64(len(b)) > uint64(len(p.mem)) {
		return syscall.EFAULT
	}
	copy(b, p.mem[va:])
	return nil
}

func (p *program) Out(va uint64, b []byte) error {
	if va == 0 || va+uint64(len(b)) > uint64(len(p.mem)) {
		return syscall.EFAULT
	}
	copy(p.mem[va:], b)
	return nil
}

func (p *program) Install(d devfs.Device, _ string, _, _ bool) (int32, error) {
	p.next++
	p.fds[p.next] = d
	return p.next, nil
}

func (p *program) File(fd int32) (any, func()) {
	if d, ok := p.fds[fd]; ok {
		return d, func() {}
	}
	return nil, nil
}

func (p *program) Wait(ready <-chan struct{}) error {
	select {
	case <-ready:
		return nil
	case <-p.sig:
		return syscall.EINTR
	case <-time.After(5 * time.Second):
		return errors.New("the test waited five seconds")
	}
}
func (p *program) Nonblocking() bool { return false }
func (p *program) Capable(int) bool  { return p.root }

func (p *program) Pin(uint64, uint64, bool) ([]uint64, func(), error) {
	return nil, nil, syscall.EFAULT
}
func (p *program) IDs() (int, uint32) { return 7, 1000 }

// alloc is n bytes of its memory.
func (p *program) alloc(n int) uint64 {
	va := p.top
	p.top += uint64(n+7) &^ 7
	return va
}

// array puts v into its memory.
func array[T any](p *program, v ...T) uint64 {
	va := p.alloc(len(v) * int(unsafe.Sizeof(v[0])))
	outSlice(p, va, v)
	return va
}

func read[T any](p *program, va uint64, n int) []T {
	v, err := inSlice[T](p, va, uint32(n), 1<<16)
	if err != nil {
		p.t.Fatal(err)
	}
	return v
}

// ask makes request code of c with q, which has the answer after it.
func ask[T any](p *program, c *Client, code uint32, q *T) error {
	va := array(p, *q)
	_, err := c.IoctlFor(uint64(code), va, p)
	*q = read[T](p, va, 1)[0]
	return err
}

// must is ask where a refusal is a failure.
func must[T any](p *program, c *Client, code uint32, q T) T {
	p.t.Helper()
	if err := ask(p, c, code, &q); err != nil {
		p.t.Fatalf("request %#x: %v", code, err)
	}
	return q
}

// refused checks that it is, with want.
func refused[T any](p *program, c *Client, code uint32, q T, want error) {
	p.t.Helper()
	if err := ask(p, c, code, &q); err != want {
		p.t.Errorf("request %#x: %v, want %v", code, err, want)
	}
}

func newCard(t *testing.T) (*Device, *fakeDriver, *program, *[]bool) {
	var mems []*fakeMem
	NewMemory = func(n int64) (Memory, error) {
		m := &fakeMem{b: make([]byte, n)}
		mems = append(mems, m)
		return m, nil
	}
	drv := &fakeDriver{}
	held := &[]bool{}
	drv.held = held
	return New(drv, 0, func(h bool) { *held = append(*held, h) }), drv, newProgram(t), held
}

// picture is a framebuffer of w x h, by number, with its buffer's handle.
func (p *program) picture(c *Client, w, h uint32) (fb, handle uint32) {
	p.t.Helper()
	d := must(p, c, ioModeCreateDumb, ModeCreateDumb{Width: w, Height: h, Bpp: 32})
	q := ModeFbCmd2{Width: w, Height: h, Pixel_format: FormatXrgb8888}
	q.Handles[0], q.Pitches[0] = d.Handle, d.Pitch
	return must(p, c, ioModeAddfb2, q).Fb_id, d.Handle
}

// light shows fb on the card's screen.
func (p *program) light(c *Client, fb uint32) {
	p.t.Helper()
	n := c.d.kms.outs[0]
	must(p, c, ioModeSetcrtc, ModeCrtc{Crtc_id: n.crtc, Fb_id: fb, Mode_valid: 1, Mode: NewMode(640, 480, 60, true),
		Count_connectors: 1, Set_connectors_ptr: array(p, n.connector)})
}
