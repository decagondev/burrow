package display

// fakeChip plays the screen's half of the chip: pipes whose pictures run by
// the clock and whose plane takes what it was told with the next one, the
// power of the far half, and monitors that answer on two wires or on
// DisplayPort's channel. It fails a test for a register nobody should
// touch, and for one that has no power.

import (
	"sync"
	"testing"
	"time"

	"burrow/kernel/drm"
)

const fakePeriod = 4 * time.Millisecond // a fast monitor, for a fast test

type fakeChip struct {
	t     *testing.T
	gen   Generation
	mu    sync.Mutex
	reg   map[uint32]uint32
	start time.Duration
	armed [pipeCount]time.Duration // when its plane was last told
	wrote []uint32                 // every register written, in order
	stuck bool                     // no pictures
	late  time.Duration            // every 7th read of a count is this much later: another program's turn
	reads int

	edid    []byte
	plug    uint32 // the monitor's wires
	refuse  int    // how many times it says no first
	bus     struct{ at, left int }
	auxAt   int // the next byte the channel reads
	auxPort uint32
	defers  int
}

func newFake(t *testing.T, gen Generation) *fakeChip {
	return &fakeChip{t: t, gen: gen, reg: map[uint32]uint32{}, start: drm.Now()}
}

// light has pipe n show c through timing tr to port, as firmware does:
// 1920x1080, 148.5 MHz in its numbers.
func (f *fakeChip) light(n, tr int, port Port, l link, c Picture) {
	set := func(off uint32, v uint32) { f.reg[trans(off, tr)] = v }
	set(regHTotal, 2199<<16|1919)
	set(regHSync, 2051<<16|2007)
	set(regVTotal, 1124<<16|1079)
	set(regVSync, 1088<<16|1083)
	fn := uint32(enable | funcHigh | funcVHigh)
	if tr == panelTrans {
		fn |= []uint32{4, 5, 6}[n]<<funcInputShift | 2<<funcModeShift
	} else {
		fn |= uint32(port)<<funcPortShift | uint32(l)<<funcModeShift
	}
	set(regFunc, fn)
	set(regConf, enable|confRuns)
	f.reg[ofPipe(regSource, n)] = uint32(c.Width-1)<<16 | uint32(c.Height-1)
	p := plane{ctl: enable | 1<<30 | formatBGRX7, stride: uint32(c.Pitch), surface: c.At}
	if f.gen == Gen9 {
		p.ctl, p.stride = enable|1<<30|formatXRGB9, uint32(c.Pitch/strideUnit)
	}
	f.reg[ofPipe(regPlane, n)], f.reg[ofPipe(regStride, n)] = p.ctl, p.stride
	f.reg[ofPipe(regSurface, n)], f.reg[ofPipe(regLive, n)] = p.surface, p.surface
	if n > 0 || tr != panelTrans {
		f.reg[regPowerOurs] |= powerOn
	}
}

// far says whether off is in the half with a power switch.
func far(off uint32) bool {
	if off == regSource { // pipe A's own
		return false
	}
	return off >= 0x60000 && off < 0x63000 || off >= 0x71000 && off < 0x73000 || off == 0x70008 || off >= 0x65000 && off < 0x66000
}

func (f *fakeChip) pipeOf(off, base uint32) (int, bool) {
	n := int(off-base) / pipeStep
	return n, off >= base && (off-base)%pipeStep == 0 && n < pipeCount
}

func (f *fakeChip) frames(at time.Duration) uint32 {
	if f.stuck {
		return 7
	}
	return uint32((at - f.start) / fakePeriod)
}

// settle has the planes take what they were told before the last picture.
func (f *fakeChip) settle(now time.Duration) {
	for n, at := range f.armed {
		if at != 0 && f.frames(at) != f.frames(now) {
			f.reg[ofPipe(regLive, n)], f.armed[n] = f.reg[ofPipe(regSurface, n)], 0
		}
	}
}

func (f *fakeChip) R32(off uint32) uint32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.pipeOf(off, regFrames); ok && f.late > 0 {
		if f.reads++; f.reads%7 == 1 {
			time.Sleep(f.late)
		}
	}
	now := drm.Now()
	f.settle(now)
	if far(off) && f.reg[regPowerOurs]&powerOn == 0 {
		f.t.Errorf("register %#x read without power", off)
	}
	if _, ok := f.pipeOf(off, regFrames); ok {
		return f.frames(now)
	}
	if _, ok := f.pipeOf(off, regLine); ok { // a picture's count goes up after its last line
		return uint32(int((now-f.start)%fakePeriod*1125/fakePeriod)+1080) % 1125
	}
	if off == regBusData {
		return f.busWord()
	}
	return f.reg[off]
}

// writable are the registers this driver may write, for one pipe or for all.
var writable = []uint32{regPlane, regStride, regSize, regSurface, regOffset, regCursor, regCursorAt, regCursorPos}
var writableOnce = []uint32{regPowerOurs, regMarks, regMarks + 4, regMarksC, regCompress, 0x45108, 0x4510C, 0x45110,
	regBusPlug, regBusOrder, regSoundPins, regSoundWake}

func (f *fakeChip) W32(off, v uint32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.settle(drm.Now())
	f.wrote = append(f.wrote, off)
	ok := false
	for _, w := range writable {
		if _, is := f.pipeOf(off, w); is {
			ok = true
		}
	}
	for _, w := range writableOnce {
		ok = ok || off == w
	}
	for i := range uint32(3) {
		ok = ok || off == regSoundSet+i*soundStep || off == regSoundMark+i*soundStep
	}
	aux := off >= regAuxA && off < regAuxA+5*auxStep || off >= regAuxBoard && off < regAuxBoard+3*auxStep
	if !ok && !aux {
		f.t.Errorf("wrote %#x to register %#x", v, off)
	}
	if far(off) && f.reg[regPowerOurs]&powerOn == 0 {
		f.t.Errorf("register %#x written without power", off)
	}
	f.reg[off] = v
	switch {
	case off == regPowerOurs && v&powerAsk != 0:
		f.reg[off] |= powerOn
	case off == regBusOrder:
		f.busOrder(v)
	case aux && off&0xFF == regAuxA&0xFF && v&auxBusy != 0:
		f.auxTalk(off, v)
	}
	if n, is := f.pipeOf(off, regSurface); is {
		f.armed[n] = drm.Now()
	}
}

func (f *fakeChip) busOrder(v uint32) {
	switch {
	case v&orderClear != 0 || v == 0:
		f.reg[regBusState] = 0
	case v&orderStop != 0:
		f.reg[regBusState] = 0
	case f.reg[regBusPlug] != f.plug || f.refuse > 0 || v>>1&0x7F != edidAddress:
		f.refuse--
		f.reg[regBusState] = busRefused
	default:
		f.bus.at, f.bus.left = int(v>>orderAt&0xFF), int(v>>orderCount&0x1FF)
		f.reg[regBusState] = busReady | busActive
	}
}

func (f *fakeChip) busWord() uint32 {
	var v uint32
	for i := 0; i < 4 && f.bus.left > 0; i++ {
		if f.bus.at < len(f.edid) {
			v |= uint32(f.edid[f.bus.at]) << (8 * i)
		}
		f.bus.at++
		f.bus.left--
	}
	if f.bus.left == 0 {
		f.reg[regBusState] = busPhase
	}
	return v
}

// auxTalk answers a packet: the monitor sits at auxPort.
func (f *fakeChip) auxTalk(reg, v uint32) {
	if f.gen == Haswell && v&0x7FF != 72 || f.auxPort != reg {
		f.reg[reg] = auxLate // this board's clock is the second
		return
	}
	get := func(i int) byte { return byte(f.reg[reg+auxData+uint32(i&^3)] >> (24 - 8*(i&3))) }
	n := int(v >> auxSize & auxSizeMask)
	kind := get(0) >> 4
	if get(2) != edidAddress || n < 3 {
		f.t.Errorf("a packet of %d bytes for %#x", n, get(2))
	}
	out := []byte{0}
	switch {
	case f.defers > 0:
		f.defers--
		out[0] = 0x80
	case kind == askWrite|askGoOn && n == 5:
		f.auxAt = int(get(4))
	case kind == askRead|askGoOn && n == 4:
		for range int(get(3)) + 1 {
			out = append(out, f.edid[f.auxAt])
			f.auxAt++
		}
	case kind != askRead || n != 3:
		f.t.Errorf("packet %#x of %d bytes", kind, n)
	}
	for i, b := range out {
		at := reg + auxData + uint32(i&^3)
		f.reg[at] = f.reg[at]&^(0xFF<<(24-8*(i&3))) | uint32(b)<<(24-8*(i&3))
	}
	f.reg[reg] = auxDone | uint32(len(out))<<auxSize
}

// fakeMemory hands out addresses and keeps what they lead to.
type fakeMemory struct {
	t       *testing.T
	next    uint32
	leads   map[uint32]uint64
	flushed map[uint64]int
}

func newMemory(t *testing.T) *fakeMemory {
	return &fakeMemory{t: t, next: 0x1000_0000, leads: map[uint32]uint64{}, flushed: map[uint64]int{}}
}

func (m *fakeMemory) Room(n, align uint32) (uint32, error) {
	a := align * pageBytes
	at := (m.next + a - 1) &^ (a - 1)
	m.next = at + n*pageBytes
	return at, nil
}

func (m *fakeMemory) Show(at uint32, frames []uint64) {
	for i, pa := range frames {
		if at+uint32(i)*pageBytes >= m.next {
			m.t.Fatal("past the room")
		}
		m.leads[at+uint32(i)*pageBytes] = pa
	}
}

func (m *fakeMemory) Flush(frames []uint64) {
	for _, pa := range frames {
		m.flushed[pa]++
	}
}

// pages is a buffer.
type pages struct {
	b  []byte
	pa uint64
}

func (p *pages) ReadAt(b []byte, off int64) (int, error)  { return copy(b, p.b[off:]), nil }
func (p *pages) WriteAt(b []byte, off int64) (int, error) { return copy(p.b[off:], b), nil }
func (p *pages) Release()                                 {}
func (p *pages) Frames() ([]uint64, error) {
	out := make([]uint64, len(p.b)/pageBytes)
	for i := range out {
		out[i] = p.pa + uint64(i)*pageBytes
	}
	return out, nil
}

var nextPA uint64 = 1 << 32

func newPages(bytes int64) (drm.Memory, error) {
	n := (bytes + pageBytes - 1) &^ (pageBytes - 1)
	nextPA += uint64(n)
	return &pages{make([]byte, n), nextPA - uint64(n)}, nil
}
