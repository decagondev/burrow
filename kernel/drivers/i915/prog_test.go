package i915

import (
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"burrow/kernel/drm"
	"burrow/kernel/fs/devfs"
)

// prog is a program: a devfs.Caller whose addresses are places in mem.
type prog struct {
	t    *testing.T
	f    *fakeChip
	mem  [1 << 20]byte
	top  uint64
	fds  []devfs.Device
	pins atomic.Int32
}

func (p *prog) In(va uint64, b []byte) error {
	if va+uint64(len(b)) > uint64(len(p.mem)) {
		return syscall.EFAULT
	}
	copy(b, p.mem[va:])
	return nil
}

func (p *prog) Out(va uint64, b []byte) error { copy(p.mem[va:], b); return nil }

// Pin is of pages that the chip's memory has copies of.
func (p *prog) Pin(va, n uint64, _ bool) ([]uint64, func(), error) {
	if va != pinnedAt {
		return nil, nil, syscall.EFAULT
	}
	m := p.f.memory(int(n / pageBytes))
	p.pins.Add(1)
	fr, _ := m.Frames()
	return fr, func() { p.pins.Add(-1) }, nil
}

const pinnedAt = 0x40000

func (p *prog) Install(d devfs.Device, _ string, _, _ bool) (int32, error) {
	p.fds = append(p.fds, d)
	return int32(len(p.fds) - 1), nil
}

func (p *prog) File(fd int32) (any, func()) {
	if int(fd) >= len(p.fds) {
		return nil, nil
	}
	return p.fds[fd], func() {}
}

func (p *prog) Wait(ready <-chan struct{}) error {
	select {
	case <-ready:
		return nil
	case <-time.After(5 * time.Second):
		p.t.Error("waited five seconds")
		return syscall.EINTR
	}
}
func (*prog) Nonblocking() bool  { return false }
func (*prog) Capable(int) bool   { return false }
func (*prog) IDs() (int, uint32) { return 1, 1000 }

func (p *prog) put(b []byte) uint64 {
	if p.top += 8; p.top > pinnedAt-4096 {
		p.top = 8
	}
	va := p.top
	p.top += uint64(len(b)+7) &^ 7
	copy(p.mem[va:], b)
	return va
}

func array[T any](p *prog, v ...T) uint64 {
	if len(v) == 0 {
		return 0
	}
	return p.put(unsafe.Slice((*byte)(unsafe.Pointer(&v[0])), uintptr(len(v))*unsafe.Sizeof(v[0])))
}

// ask makes request n with q, which has the answer after it.
func ask[T any](p *prog, c *drm.Client, n uint32, q *T) error {
	b := unsafe.Slice((*byte)(unsafe.Pointer(q)), unsafe.Sizeof(*q))
	va := p.put(b)
	_, err := c.IoctlFor(uint64(3<<30|uint32(len(b))<<16|'d'<<8|n), va, p)
	copy(b, p.mem[va:])
	return err
}

func must[T any](p *prog, c *drm.Client, n uint32, q T) T {
	p.t.Helper()
	if err := ask(p, c, n, &q); err != nil {
		p.t.Fatalf("request %#x: %v", n, err)
	}
	return q
}

func refused[T any](p *prog, c *drm.Client, n uint32, q T, want error) {
	p.t.Helper()
	if err := ask(p, c, n, &q); err != want {
		p.t.Errorf("request %#x with %+v: %v, want %v", n, q, err, want)
	}
}

// memory is a buffer's, in the fake chip's.
func (f *fakeChip) memory(n int) *fakeMemory {
	m := &fakeMemory{f: f}
	for range n {
		pa, b, _ := f.page()
		m.pa, m.b = append(m.pa, pa), append(m.b, b)
	}
	return m
}

type fakeMemory struct {
	f  *fakeChip
	pa []uint64
	b  [][]byte
}

func (m *fakeMemory) ReadAt(p []byte, off int64) (int, error) {
	m.f.mu.Lock()
	defer m.f.mu.Unlock()
	return copy(p, m.b[off/pageBytes][off%pageBytes:]), nil
}

func (m *fakeMemory) WriteAt(p []byte, off int64) (int, error) {
	m.f.mu.Lock()
	defer m.f.mu.Unlock()
	return copy(m.b[off/pageBytes][off%pageBytes:], p), nil
}

func (m *fakeMemory) Frames() ([]uint64, error) { return m.pa, nil }

// Release: whoever reads it now reads what is no longer the program's.
func (m *fakeMemory) Release() {
	m.f.mu.Lock()
	defer m.f.mu.Unlock()
	for _, pa := range m.pa {
		delete(m.f.mem, pa)
	}
}

// card is a device of the fake chip with a program.
func card(t *testing.T) (*fakeChip, *GPU, *drm.Device, *prog) {
	t.Helper()
	f := newChip(t)
	g := f.start(Options{ID: 0x3E9B, Revision: 2})
	drm.NewMemory = func(n int64) (drm.Memory, error) { return f.memory(int(n / pageBytes)), nil }
	return f, g, drm.New(g, 0, nil), &prog{t: t, f: f}
}

// buffer makes one of n pages.
func (p *prog) buffer(c *drm.Client, n int) uint32 {
	p.t.Helper()
	return must(p, c, reqCreate, gemCreate{Size: uint64(n) * pageBytes}).Handle
}

// fill writes commands into a buffer, read gets a word back.
func (p *prog) fill(c *drm.Client, h uint32, cmds ...[]uint32) {
	o := c.Object(h)
	defer o.Unref()
	var b []byte
	for _, l := range append(cmds, []uint32{miBatchEnd, miNoop}) {
		for _, v := range l {
			b = le.AppendUint32(b, v)
		}
	}
	o.Mem.WriteAt(b, 0)
}

func (p *prog) read(c *drm.Client, h uint32) uint32 {
	o := c.Object(h)
	defer o.Unref()
	b := make([]byte, 4)
	o.Mem.ReadAt(b, 0)
	return le.Uint32(b)
}

// work is an execbuffer of a batch and what it writes to.
func (p *prog) work(ctx, batch uint32, batchVA uint64, data uint32, dataVA uint64) execbuffer {
	return execbuffer{Objects: array(p, execObject{Handle: batch, At: batchVA, Flags: objectPinned},
		execObject{Handle: data, At: dataVA, Flags: objectPinned | objectWrite}), Count: 2,
		Flags: execNoReloc | execByIndex | execFirst, Context: uint64(ctx)}
}
