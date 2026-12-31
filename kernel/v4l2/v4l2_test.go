package v4l2

// v4l2_test.go - W60-S07: the requests a program makes, on a camera the
// test runs, with the program's memory a map of addresses. What Linux
// answers was read in its v4l2 and uvc sources and seen with v4l2-ctl
// in webcam-smoke.

import (
	"bytes"
	"errors"
	"io/fs"
	"syscall"
	"testing"
	"time"

	"burrow/kernel/fs/devfs"
)

type fakeCamera struct {
	give    func([]byte, time.Duration)
	started Mode
	stops   int
	value   int32
}

func (c *fakeCamera) Name() string  { return "Fake" }
func (c *fakeCamera) Where() string { return "usb-1" }
func (c *fakeCamera) Formats() []Format {
	return []Format{
		{FourCC: FourCC("YUYV"), Name: "YUYV 4:2:2", RowBytes: 2, Sizes: []Size{
			{640, 480, 614400, []uint32{333333, 666666}, 333333}, {320, 240, 153600, []uint32{333333, 666666, 10000000}, 666666}}},
		{FourCC: FourCC("MJPG"), Name: "Motion-JPEG", Compressed: true, Sizes: []Size{{1280, 720, 1 << 20, []uint32{333333}, 333333}}},
	}
}
func (c *fakeCamera) Start(m Mode, got func([]byte, time.Duration)) error {
	c.give, c.started = got, m
	return nil
}
func (c *fakeCamera) Stop() { c.stops++; c.give = nil }
func (c *fakeCamera) Controls() []Control {
	return []Control{{ID: Contrast, Name: "Contrast", Max: 255, Step: 5, Default: 30},
		{ID: Brightness, Name: "Brightness", Min: -10, Max: 10, Step: 1},
		{ID: PowerLine, Name: "Power Line Frequency", Max: 2, Step: 1, Menu: []string{"Disabled", "50 Hz", "60 Hz"}}}
}
func (c *fakeCamera) Get(uint32) (int32, error)   { return c.value, nil }
func (c *fakeCamera) Set(_ uint32, v int32) error { c.value = v; return nil }

type fakeMemory struct {
	b     []byte
	freed bool
}

func (m *fakeMemory) WriteAt(b []byte, off int64) (int, error) { return copy(m.b[off:], b), nil }
func (m *fakeMemory) Release()                                 { m.freed = true }

func TestMain(m *testing.M) {
	NewMemory = func(n int64) (Memory, error) { return &fakeMemory{b: make([]byte, n)}, nil }
	m.Run()
}

// program is an open camera and the memory of who opened it.
type program struct {
	*testing.T
	h *handle
}

func open(t *testing.T, d *Device) program {
	t.Helper()
	h, err := d.Open()
	if err != nil {
		t.Fatal(err)
	}
	return program{t, h.(*handle)}
}

// ask makes a request with a structure whose first numbers are given.
func (p program) ask(req uint64, first ...uint32) ([]byte, error) {
	b := make([]byte, req>>16&0x3FFF)
	for i, v := range first {
		le.PutUint32(b[4*i:], v)
	}
	return b, p.with(req, b)
}

func (p program) with(req uint64, b []byte) error {
	_, err := p.h.Ioctl(req, 0, func(_ uint64, x []byte) error { copy(x, b); return nil },
		func(_ uint64, x []byte) error { copy(b, x); return nil })
	return err
}

func (p program) must(req uint64, first ...uint32) []byte {
	p.Helper()
	b, err := p.ask(req, first...)
	if err != nil {
		p.Fatalf("request %#x: %v", req, err)
	}
	return b
}

func (p program) refused(want error, req uint64, first ...uint32) {
	p.Helper()
	if _, err := p.ask(req, first...); !errors.Is(err, want) {
		p.Errorf("request %#x %v: %v, want %v", req, first, err, want)
	}
}

func words(b []byte, at ...int) []uint32 {
	var out []uint32
	for _, i := range at {
		out = append(out, le.Uint32(b[i:]))
	}
	return out
}

func same(t *testing.T, what string, got []uint32, want ...uint32) {
	t.Helper()
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%s: %x, want %x", what, got, want)
			return
		}
	}
}

func TestWhatACameraSaysOfItself(t *testing.T) {
	p := open(t, New(&fakeCamera{}))
	b := p.must(queryCap)
	if string(bytes.TrimRight(b[16:48], "\x00")) != "Fake" || le.Uint32(b[88:]) != 0x04200001 {
		t.Errorf("capabilities %x, card %q", b[84:92], b[16:48])
	}
	if b := p.must(enumFmt, 1, 1); string(b[44:48]) != "MJPG" || b[8] != 1 {
		t.Errorf("second format %q, flags %d", b[44:48], b[8])
	}
	p.refused(syscall.EINVAL, enumFmt, 2, 1)
	p.refused(syscall.EINVAL, enumFmt, 0, 2) // of an output
	same(t, "second size", words(p.must(enumSizes, 1, FourCC("YUYV")), 8, 12, 16), 1, 320, 240)
	p.refused(syscall.EINVAL, enumSizes, 0, FourCC("H264"))
	same(t, "third rate", words(p.must(enumIntervals, 2, FourCC("YUYV"), 320, 240), 16, 20, 24), 1, 1, 1)
	p.refused(syscall.EINVAL, enumIntervals, 0, FourCC("YUYV"), 321, 240)
	p.refused(syscall.ENOTTY, 0xC0405610) // VIDIOC_EXPBUF
	p.refused(syscall.EINVAL, enumInput, 1)
}

func TestFormats(t *testing.T) {
	d := New(&fakeCamera{})
	p, other := open(t, d), open(t, d)
	same(t, "at first", words(p.must(getFmt, 1), 8, 12, 16, 20, 24, 28), 640, 480, FourCC("YUYV"), 1, 1280, 614400)
	same(t, "a try", words(p.must(tryFmt, 1, 0, 300, 200, FourCC("YUYV")), 8, 12), 320, 240)
	same(t, "a try changes nothing", words(p.must(getFmt, 1), 8), 640)
	same(t, "a format it has not", words(p.must(tryFmt, 1, 0, 4000, 4000, FourCC("H264")), 8, 16), 640, FourCC("YUYV"))
	same(t, "set", words(p.must(setFmt, 1, 0, 9999, 9999, FourCC("MJPG")), 8, 12, 24, 28), 1280, 720, 0, 1<<20)
	same(t, "the other sees it", words(other.must(getFmt, 1), 8), 1280)
	other.refused(syscall.EBUSY, setFmt, 1, 0, 320, 240, FourCC("YUYV"))
	p.h.Close()
	other.must(setFmt, 1, 0, 320, 240, FourCC("YUYV"))
	same(t, "rate", words(other.must(setParm, 1, 0, 0, 1, 14), 4, 12, 16), capTimePerFrame, 1, 15)
	same(t, "rate kept", words(other.must(getParm, 1), 12, 16), 1, 15)
}

func TestPictures(t *testing.T) {
	cam := &fakeCamera{}
	d := New(cam)
	p := open(t, d)
	p.must(setFmt, 1, 0, 320, 240, FourCC("YUYV"))
	p.refused(syscall.EINVAL, streamOn, 1)
	p.refused(syscall.EINVAL, reqBufs, 4, 1, 2) // USERPTR
	if b := p.must(reqBufs, 1, 1, 1); b[0] != 2 {
		t.Fatalf("%d buffers", b[0])
	}
	open(t, d).refused(syscall.EBUSY, reqBufs, 2, 1, 1)
	p.refused(syscall.EBUSY, setFmt, 1)
	b := p.must(queryBuf, 1, 1)
	same(t, "the second buffer", words(b, 64, 72), pageBytesOf(153600), 153600)
	mem, err := p.h.MapBuffer(uint64(le.Uint32(b[64:])), 153600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.h.MapBuffer(4096, 4096); err == nil {
		t.Error("mapped from the middle of one")
	}
	queue := func(i uint32) error {
		x := make([]byte, 88)
		le.PutUint32(x, i)
		x[4], x[60] = 1, 1
		return p.with(qBuf, x)
	}
	take := func() ([]byte, error) {
		x := make([]byte, 88)
		x[4], x[60] = 1, 1
		err := p.with(dqBuf, x)
		return x, err
	}
	if ev, _ := p.h.Poll(); ev != pollErr {
		t.Errorf("poll before it runs: %x", ev)
	}
	if queue(1) != nil || queue(0) != nil || queue(0) == nil {
		t.Error("queueing")
	}
	p.must(streamOn, 1)
	if cam.started != (Mode{0, 1, 333333}) {
		t.Errorf("started %+v", cam.started)
	}
	if _, err := take(); err != syscall.EAGAIN {
		t.Errorf("nothing there: %v", err)
	}
	ev, changed := p.h.Poll()
	cam.give([]byte{1, 2, 3}, 1500*time.Millisecond)
	<-changed
	if now, _ := p.h.Poll(); ev != 0 || now != pollIn {
		t.Errorf("poll %x, then %x", ev, now)
	}
	cam.give([]byte{4}, 0)
	cam.give([]byte{5}, 0) // lost: no buffer
	x, err := take()
	if err != nil || !bytes.Equal(mem.(*fakeMemory).b[:3], []byte{1, 2, 3}) {
		t.Fatalf("the first picture: %v", err)
	}
	same(t, "first", words(x, 0, 8, 12, 24, 32, 56), 1, 3, bufMapped|bufMonotonic|bufStart, 1, 500000, 0)
	take()
	queue(1)
	cam.give([]byte{6}, 0)
	x, _ = take()
	same(t, "after one lost", words(x, 0, 56), 1, 3)
	p.must(streamOff, 1)
	if _, err := take(); err != syscall.EINVAL || cam.stops != 1 {
		t.Errorf("stopped: %v, %d stops", err, cam.stops)
	}
	p.must(reqBufs, 0, 1, 1)
	if !mem.(*fakeMemory).freed {
		t.Error("the memory was kept")
	}
}

func pageBytesOf(n int) uint32 { return uint32(pageUp(n)) }

func TestControls(t *testing.T) {
	cam := &fakeCamera{}
	p := open(t, New(cam))
	b := p.must(queryCtrl, ctrlNext)
	same(t, "heading", words(b, 0, 4, 40, 44, 48, 52, 56), UserClass, ctrlClass, 0, 0, 0, 0, ctrlNoAccess)
	p.refused(syscall.EACCES, getCtrl, UserClass)
	p.refused(syscall.EACCES, setCtrl, UserClass, 1)
	b = p.must(queryCtrl, UserClass|ctrlNext)
	same(t, "first", words(b, 0, 4, 40, 44), Brightness, 1, 0xFFFFFFF6, 10)
	same(t, "next", words(p.must(queryCtrl, Brightness|ctrlNext), 0), Contrast)
	p.refused(syscall.EINVAL, queryCtrl, PowerLine|ctrlNext)
	p.refused(syscall.EINVAL, queryCtrl, Gamma)
	if b := p.must(queryMenu, PowerLine, 1); string(b[8:13]) != "50 Hz" {
		t.Errorf("%q", b[8:40])
	}
	p.refused(syscall.EINVAL, queryMenu, PowerLine, 3)
	p.refused(syscall.ERANGE, setCtrl, PowerLine, 7)
	same(t, "set to a step", words(p.must(setCtrl, Contrast, 33), 4), 35)
	same(t, "and read", words(p.must(getCtrl, Contrast), 4), 35)
	p.must(setCtrl, Contrast, 9999)
	if cam.value != 255 {
		t.Errorf("past the end: %d", cam.value)
	}
}

func TestSeveralControls(t *testing.T) {
	cam := &fakeCamera{value: 7}
	p := open(t, New(cam))
	const head, list = 0x1000, 0x2000
	ask := func(req uint64, which uint32, ids ...uint32) ([]byte, []byte, error) {
		h, l := make([]byte, 32), make([]byte, extCtrlBytes*len(ids))
		le.PutUint32(h, which)
		le.PutUint32(h[4:], uint32(len(ids)))
		le.PutUint64(h[24:], list)
		for i, id := range ids {
			le.PutUint32(l[i*extCtrlBytes:], id)
			le.PutUint32(l[i*extCtrlBytes+12:], 5)
		}
		at := map[uint64][]byte{head: h, list: l}
		_, err := p.h.Ioctl(req, head, func(va uint64, x []byte) error { copy(x, at[va]); return nil },
			func(va uint64, x []byte) error { copy(at[va], x); return nil })
		return h, l, err
	}
	if _, l, err := ask(getExtCtrls, 0, Brightness, Contrast); err != nil || l[12] != 7 || l[32] != 7 {
		t.Errorf("%v %v", l, err)
	}
	if _, l, err := ask(getExtCtrls, whichDefault, Contrast); err != nil || l[12] != 30 {
		t.Errorf("default: %v %v", l, err)
	}
	if h, _, err := ask(setExtCtrls, 0, Contrast, Gamma); err != syscall.EINVAL || h[8] != 2 || cam.value != 7 {
		t.Errorf("one it has not: %v, index %d, value %d", err, h[8], cam.value)
	}
	if h, _, err := ask(tryExtCtrls, 0, Contrast, Gamma); err != syscall.EINVAL || h[8] != 1 {
		t.Errorf("tried: %v, index %d", err, h[8])
	}
	if _, _, err := ask(getExtCtrls, whichRequest+0x10000, UserClass); err != syscall.EINVAL { // the least it may be
		t.Errorf("the least: %v", err)
	}
	if _, _, err := ask(getExtCtrls, whichRequest); err != syscall.EINVAL {
		t.Errorf("of a request: %v", err)
	}
	if _, _, err := ask(setExtCtrls, 0x980000, Contrast); err != nil || cam.value != 5 {
		t.Errorf("set: %v, value %d", err, cam.value)
	}
}

// folder is a /dev.
type folder map[string]devfs.Device

func (f folder) Register(n string, d devfs.Device, _ fs.FileMode) error { f[n] = d; return nil }
func (f folder) Unregister(n string) error                              { delete(f, n); return nil }

func TestPulledOut(t *testing.T) {
	dev, cam := folder{}, &fakeCamera{}
	_, second, _ := Add(dev, &fakeCamera{})
	name, remove, err := Add(dev, cam)
	if err != nil || name != "video1" {
		t.Fatal(name, err)
	}
	p := open(t, dev[name].(*Device))
	p.must(reqBufs, 2, 1, 1)
	p.must(qBuf, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1)
	p.must(streamOn, 1)
	_, changed := p.h.Poll()
	remove()
	<-changed
	if ev, _ := p.h.Poll(); ev != pollErr|pollHup || cam.stops != 1 {
		t.Errorf("poll %x, %d stops", ev, cam.stops)
	}
	p.refused(syscall.ENODEV, queryCap)
	p.h.Close()
	if _, there := dev[name]; there || cam.stops != 1 {
		t.Error("still there, or stopped twice")
	}
	second()
}
