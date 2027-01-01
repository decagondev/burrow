package virtiogpu

import (
	"encoding/binary"
	"errors"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"burrow/kernel/drm"
	"burrow/kernel/fs/devfs"
	"burrow/kernel/virtio"
)

// run3D is the host's side of render.go.
func (f *fakeGPU) run3D(typ, ctx uint32, b, out []byte) uint32 {
	u := func(i int) uint32 { return le.Uint32(b[i*4:]) }
	switch typ {
	case cmdCapsetInfo:
		le.PutUint32(out, u(0)+1) // virgl, virgl2
		le.PutUint32(out[4:], 2)
		le.PutUint32(out[8:], 100)
	case cmdGetCapset:
		out[0] = byte(u(0)) * 0x11
	case cmdContextCreate:
		f.contexts[ctx] = map[uint32]bool{}
	case cmdContextDestroy:
		delete(f.contexts, ctx)
	case cmdContextAttach:
		f.contexts[ctx][u(0)] = true
	case cmdContextDetach:
		delete(f.contexts[ctx], u(0))
	case cmdCreate3D:
		if u(4) > 4096 { // its width
			return respErr
		}
		f.pictures[u(0)] = &resource{w: int(u(4)), h: int(u(5))}
	case cmdTransferTo3D, cmdTransferFrom3D:
		if !f.contexts[ctx][u(8)] {
			return respErr
		}
	case cmdSubmit3D:
		if f.contexts[ctx] == nil {
			return respErr
		}
		f.streams = append(f.streams, append([]byte(nil), b[8:8+u(0)]...))
	default:
		return respErr
	}
	return respOK
}

func (f *fakeGPU) release() {
	f.mu.Lock()
	for _, use := range f.held {
		use()
	}
	f.held = nil
	f.mu.Unlock()
	f.interrupt(virtio.ISRQueue)
}

// prog is a program: a devfs.Caller whose addresses are places in mem.
type prog struct {
	t   *testing.T
	mem [1 << 14]byte
	top uint64
	fds []devfs.Device
}

func (p *prog) In(va uint64, b []byte) error  { copy(b, p.mem[va:]); return nil }
func (p *prog) Out(va uint64, b []byte) error { copy(p.mem[va:], b); return nil }
func (p *prog) Install(d devfs.Device, _ string, _, _ bool) (int32, error) {
	p.fds = append(p.fds, d)
	return int32(len(p.fds) - 1), nil
}
func (p *prog) File(fd int32) (any, func()) { return p.fds[fd], func() {} }
func (p *prog) Wait(ready <-chan struct{}) error {
	select {
	case <-ready:
		return nil
	case <-time.After(5 * time.Second):
		return errors.New("waited five seconds")
	}
}
func (*prog) Nonblocking() bool { return false }
func (*prog) Capable(int) bool  { return false }

func (*prog) Pin(uint64, uint64, bool) ([]uint64, func(), error) { return nil, nil, syscall.EFAULT }
func (*prog) IDs() (int, uint32)                                 { return 1, 1000 }

func (p *prog) put(b []byte) uint64 {
	p.top += 8
	va := p.top
	p.top += uint64(len(b)+7) &^ 7
	copy(p.mem[va:], b)
	return va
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

// card3D is a fake card that draws, with its render node's opener.
func card3D(t *testing.T) (*fakeGPU, func() *drm.Client, *prog) {
	t.Helper()
	f := newFakeWith(t, featVirgl|featEDID|featIndirect)
	f.Config.W32(cfgCapsets, 2)
	if err := f.g.start3D(); err != nil {
		t.Fatal(err)
	}
	drm.NewMemory = func(n int64) (drm.Memory, error) { return f.buffer(int(n / pageBytes)), nil }
	d := drm.New(f.g, 0, nil)
	return f, func() *drm.Client { return d.OpenRender() }, &prog{t: t}
}

func (f *fakeGPU) reaches() (n []int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.contexts {
		n = append(n, len(c))
	}
	return n
}

// The structs are as long as Linux's headers say.
func TestRequestSizes(t *testing.T) {
	for name, s := range map[string][2]uintptr{"map": {unsafe.Sizeof(mapReq{}), 16}, "execbuffer": {unsafe.Sizeof(execbuffer{}), 64},
		"getparam": {unsafe.Sizeof(getparam{}), 16}, "create": {unsafe.Sizeof(resourceCreate{}), 56}, "info": {unsafe.Sizeof(resourceInfo{}), 16},
		"transfer": {unsafe.Sizeof(transfer{}), 44}, "wait": {unsafe.Sizeof(waitReq{}), 8}, "caps": {unsafe.Sizeof(getCaps{}), 24}} {
		if s[0] != s[1] {
			t.Errorf("%s: %d bytes, want %d", name, s[0], s[1])
		}
	}
}

func TestParamsAndCaps(t *testing.T) {
	_, open, p := card3D(t)
	c := open()
	at := p.put(make([]byte, 8))
	for param, want := range map[uint64]uint32{param3D: 1, paramCapsFix: 1, 3: 0, 6: 0, paramCapsets: 1<<1 | 1<<2} {
		must(p, c, reqGetparam, getparam{param, at})
		if v := binary.LittleEndian.Uint32(p.mem[at:]); v != want {
			t.Errorf("parameter %d is %d, want %d", param, v, want)
		}
	}
	must(p, c, reqGetCaps, getCaps{ID: 2, Version: 2, Addr: at, Size: 4})
	if p.mem[at] != 0x22 {
		t.Errorf("capabilities %#x", p.mem[at])
	}
	if err := ask(p, c, reqGetCaps, &getCaps{ID: 9, Addr: at, Size: 4}); err != syscall.EINVAL {
		t.Errorf("unknown capabilities: %v", err)
	}
}

// Each program's context reaches what the program has, and no more.
func TestContextsReachTheirOwn(t *testing.T) {
	f, open, p := card3D(t)
	a, b := open(), open()
	if len(f.reaches()) != 0 {
		t.Error("a context for a program that draws nothing")
	}
	r := must(p, a, reqResourceCreate, resourceCreate{Target: 2, Width: 64, Height: 64, Depth: 1, ArraySize: 1, Size: 64 * 64 * 4})
	if i := must(p, a, reqResourceInfo, resourceInfo{Bo: r.Bo}); i.Resource != r.Resource || i.Size != 16384 {
		t.Errorf("%+v", i)
	}
	if err := ask(p, a, reqResourceCreate, &resourceCreate{Width: 9999}); err != syscall.EINVAL {
		t.Errorf("one the host refuses: %v", err)
	}
	if err := ask(p, b, reqTransferTo, &transfer{Bo: r.Bo}); err != syscall.ENOENT {
		t.Errorf("another's: %v", err)
	}
	f.g.NewSession(nil)
	must(p, a, reqTransferTo, transfer{Bo: r.Bo})
	must(p, a, reqWait, waitReq{Handle: r.Bo})
	if n := f.reaches(); len(n) != 1 || n[0] != 1 {
		t.Errorf("contexts reach %v", n)
	}
	b.Close()
	a.Close()
	if n := f.reaches(); len(n) != 0 || len(f.pictures) != 0 {
		t.Errorf("after both: contexts %v, %d resources", n, len(f.pictures))
	}
}

func TestExecbuffer(t *testing.T) {
	f, open, p := card3D(t)
	c := open()
	r := must(p, c, reqResourceCreate, resourceCreate{Width: 8, Height: 8, Depth: 1, ArraySize: 1})
	f.mu.Lock()
	f.hold = true
	f.mu.Unlock()
	stream := make([]byte, 9000) // more than two pages
	stream[8999] = 7
	q := must(p, c, reqExecbuffer, execbuffer{Flags: execFenceOut, Size: 9000, Command: p.put(stream),
		Bos: p.put([]byte{byte(r.Bo), 0, 0, 0}), CountBos: 1})
	out := p.fds[q.FenceFD].(*drm.SyncFile)
	if err := ask(p, c, reqWait, &waitReq{r.Bo, waitNowait}); err != syscall.EBUSY {
		t.Errorf("before it is done: %v", err)
	}
	if rev, _ := out.Poll(); rev != 0 {
		t.Error("its fence is over before it is")
	}
	time.AfterFunc(20*time.Millisecond, f.release)
	must(p, c, reqWait, waitReq{Handle: r.Bo})
	if rev, _ := out.Poll(); rev == 0 {
		t.Error("its fence is not over")
	}
	if len(f.streams) != 1 || f.streams[0][8999] != 7 {
		t.Error("the host got other commands")
	}
	for name, bad := range map[string]execbuffer{"flags": {Flags: 4}, "a part of a word": {Size: 3}, "too long": {Size: 1 << 24}} {
		if err := ask(p, c, reqExecbuffer, &bad); err != syscall.EINVAL {
			t.Errorf("%s: %v", name, err)
		}
	}
}
