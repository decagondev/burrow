// Package virtiogpu drives QEMU's virtio-gpu (W61-S03): screens of any size
// that a buffer in guest memory is copied to on request, and a cursor the
// viewer draws. It is what kernel/drm is tested on, and how a virtual
// machine's window follows its size. Commands go through one queue and the
// cursor's through another; each is one descriptor that names a table of
// pages, so a buffer of thousands of pages is still one command. Never
// hands the device a page that may be freed while it has it.
// Docs: ADR-0023; the virtio 1.2 specification, 5.7.
package virtiogpu

import (
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"burrow/kernel/drm"
	"burrow/kernel/virtio"
)

// Features and the device's configuration.
const (
	featVirgl    = 1 << 0
	featEDID     = 1 << 1
	featIndirect = 1 << 28

	cfgEventsRead  = 0
	cfgEventsClear = 4
	cfgScanouts    = 8
	cfgCapsets     = 12
	eventDisplay   = 1
)

// Commands and answers.
const (
	cmdDisplayInfo   = 0x100
	cmdCreate2D      = 0x101
	cmdUnref         = 0x102
	cmdSetScanout    = 0x103
	cmdFlush         = 0x104
	cmdTransfer2D    = 0x105
	cmdAttachBacking = 0x106
	cmdGetEDID       = 0x10A
	cmdUpdateCursor  = 0x300
	cmdMoveCursor    = 0x301

	respOK      = 0x1100
	respErr     = 0x1200
	headerBytes = 24

	maxScanouts = 16
	edidMax     = 1024
)

// Pixel formats as the device calls them.
const (
	formatBGRA = 1 // DRM's ARGB8888
	formatBGRX = 2 // DRM's XRGB8888
)

const (
	queueMax  = 64
	waitMax   = 10 * time.Second
	pageBytes = 4096
)

var le = binary.LittleEndian

// DMAPage hands out one zeroed DMA page (driver.Env.DMAPage).
type DMAPage func() (pa uint64, mem []byte, err error)

// GPU is a set-up device.
type GPU struct {
	dev     *virtio.Device
	control *ring
	cursorQ *ring
	edid    bool
	virgl   bool     // the host draws for us (render.go)
	capsets []capset // what the host's GL can do; none: 2D only
	outputs []*output
	bus     drm.Bus
	unique  string
	console *firmware // nil: the text console is elsewhere

	mu   sync.Mutex
	next uint32 // resource numbers

	fence atomic.Uint64 // the last one's number at the host

	changed atomic.Pointer[func()] // a window's size changed
}

// New sets the device up: features, queues, its screens.
func New(dev *virtio.Device, dma DMAPage) (*GPU, error) {
	agreed, err := dev.Negotiate(featVirgl | featEDID | featIndirect)
	if err != nil {
		return nil, err
	}
	if agreed&featIndirect == 0 {
		return nil, errors.New("virtiogpu: the device takes no descriptor tables")
	}
	g := &GPU{dev: dev, edid: agreed&featEDID != 0}
	for i, r := range []**ring{&g.control, &g.cursorQ} {
		if *r, err = newRing(dev, uint16(i), dma); err != nil {
			return nil, err
		}
	}
	dev.Ready()
	n := min(int(dev.Config.R32(cfgScanouts)), maxScanouts)
	if n == 0 {
		return nil, errors.New("virtiogpu: no screens")
	}
	for i := range n {
		g.outputs = append(g.outputs, &output{g: g, index: i})
	}
	g.virgl = agreed&featVirgl != 0
	return g, nil
}

// SetChanged has f called when a window's size changes.
func (g *GPU) SetChanged(f func()) { g.changed.Store(&f) }

// Interrupt takes the finished commands; true if the interrupt was ours.
func (g *GPU) Interrupt() bool {
	isr := g.dev.ReadISR()
	if isr == 0 {
		return false
	}
	g.control.reap()
	g.cursorQ.reap()
	if isr&virtio.ISRConfig != 0 && g.dev.Config.R32(cfgEventsRead)&eventDisplay != 0 {
		g.dev.Config.W32(cfgEventsClear, eventDisplay)
		if f := g.changed.Load(); f != nil {
			go (*f)() // it asks the device, whose answer comes here
		}
	}
	return true
}

// command is a request's header and its body of u32s and u64s.
func command(typ uint32, body ...any) []byte {
	b := make([]byte, headerBytes, headerBytes+64)
	le.PutUint32(b, typ)
	for _, v := range body {
		switch v := v.(type) {
		case uint32:
			b = le.AppendUint32(b, v)
		case uint64:
			b = le.AppendUint64(b, v)
		}
	}
	return b
}

// do runs a command and returns its answer's body, of at most n bytes.
func (g *GPU) do(req []byte, n int) ([]byte, error) {
	resp, err := g.control.do(req, headerBytes+n)
	if err != nil {
		return nil, err
	}
	if t := le.Uint32(resp); t < respOK || t >= respErr {
		return nil, fmt.Errorf("virtiogpu: command %#x: the device says %#x", le.Uint32(req), t)
	}
	return resp[headerBytes:], nil
}

func (g *GPU) resource() uint32 { g.mu.Lock(); defer g.mu.Unlock(); g.next++; return g.next }

// Info, Outputs, Prepare and Forget make it a drm.Driver.
func (g *GPU) Info() drm.Info {
	return drm.Info{Name: "virtio_gpu", Desc: "virtio GPU", Date: "0", Version: [3]int32{0, 1, 0}, Unique: g.unique, Bus: g.bus,
		Cursor: [2]int{cursorSide, cursorSide}, Modifiers: true, Hotspot: true, Render: len(g.capsets) > 0, Console: g.console != nil}
}

func (g *GPU) Outputs() []drm.Output {
	var out []drm.Output
	for _, o := range g.outputs {
		out = append(out, o)
	}
	return out
}

// picture is a buffer the device knows: its number there and its shape.
type picture struct {
	id            uint32
	pitch, height int
	drawn         bool // the host draws in it: nothing to bring there, in any rows
}

// Prepare tells the device of o, as rows of fb's pitch.
func (g *GPU) Prepare(o *drm.Object, fb *drm.ModeFbCmd2) error {
	const cpp = 4
	if p, ok := o.Priv.(*picture); ok && p.drawn {
		return nil
	}
	pitch := int(fb.Pitches[0])
	if fb.Offsets[0] != 0 || pitch%cpp != 0 {
		return syscall.EINVAL
	}
	if p, ok := o.Priv.(*picture); ok {
		if p.pitch != pitch {
			return syscall.EINVAL // the device has it in other rows
		}
		return nil
	}
	format := uint32(formatBGRX)
	if fb.Pixel_format == drm.FormatArgb8888 {
		format = formatBGRA
	}
	frames, err := o.Mem.Frames()
	if err != nil {
		return syscall.ENOMEM
	}
	p := &picture{id: g.resource(), pitch: pitch, height: int(o.Bytes) / pitch}
	if err := g.create(p, format, runs(frames)); err != nil {
		return syscall.EIO
	}
	o.Priv = p
	return nil
}

// run is a stretch of physical memory.
type run struct {
	pa    uint64
	bytes uint32
}

func runs(frames []uint64) []run {
	var rs []run
	for _, pa := range frames {
		if n := len(rs); n > 0 && rs[n-1].pa+uint64(rs[n-1].bytes) == pa && rs[n-1].bytes < 1<<30 {
			rs[n-1].bytes += pageBytes
			continue
		}
		rs = append(rs, run{pa, pageBytes})
	}
	return rs
}

func (g *GPU) create(p *picture, format uint32, mem []run) error {
	return g.createAs(p, command(cmdCreate2D, p.id, format, uint32(p.pitch/4), uint32(p.height)), mem)
}

// createAs makes p with the command make, and gives it its memory.
func (g *GPU) createAs(p *picture, make []byte, mem []run) error {
	if _, err := g.do(make, 0); err != nil {
		return err
	}
	attach := command(cmdAttachBacking, p.id, uint32(len(mem)))
	for _, r := range mem {
		attach = le.AppendUint64(attach, r.pa)
		attach = le.AppendUint32(attach, r.bytes)
		attach = le.AppendUint32(attach, 0)
	}
	if _, err := g.do(attach, 0); err != nil {
		g.do(command(cmdUnref, p.id, uint32(0)), 0)
		return err
	}
	return nil
}

// Forget has the device let go of o before its pages are freed.
func (g *GPU) Forget(o *drm.Object) {
	if p, ok := o.Priv.(*picture); ok {
		g.do(command(cmdUnref, p.id, uint32(0)), 0)
		o.Priv = nil
	}
}
