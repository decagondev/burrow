package i915

// image.go - a context's image: a page for its own status, then the state
// the engine loads when the context starts and saves when it stops. Its first
// page of state is commands that load registers, whose layout the engine
// fixes; the driver fills in the ring, the addresses and how to start.
// Layout and values are Linux's for Gen9 (intel_lrc.c, MIT licence).

// Words of the state page where a register's value stands.
const (
	wordControl   = 0x03
	wordRingHead  = 0x05
	wordRingTail  = 0x07
	wordRingStart = 0x09
	wordRingCtl   = 0x0B
	wordPerBatch  = 0x19
	wordIndirect  = 0x1B
	wordIndirAt   = 0x1D
	wordRootHigh  = 0x31
	wordRootLow   = 0x33
	wordPower     = 0x43
	wordMode      = 0x55
	wordBatchOff  = 0x65

	controlNoRestore = 1 << 0
	controlResource  = 1 << 1
	controlNoSave    = 1 << 2
	controlNoSync    = 1 << 3 // no switch to another context at a wait
	indirectAt       = 0x26 << 6
	lineBytes        = 64
	ringPages        = 4
	ringBytes        = ringPages * pageBytes
	ringValid        = 1 << 0

	statePage = 1 // in the image
)

// A row of registers in the state page: skip words, then a command that
// loads regs (offsets from the engine's base).
type row struct {
	skip   int
	posted bool
	regs   []uint32
}

// common is what both engines' images begin with.
var common = []row{
	{1, true, []uint32{0x244, 0x34, 0x30, 0x38, 0x3C, 0x168, 0x140, 0x110, 0x11C, 0x114, 0x118, 0x1C0, 0x1C4, 0x1C8}},
	{3, true, []uint32{0x3A8, 0x28C, 0x288, 0x284, 0x280, 0x27C, 0x278, 0x274, 0x270}},
}

// last is what they end with: among others the general registers, 0x600 up.
func last() row {
	regs := []uint32{0x28, 0x9C, 0xC0, 0x178, 0x17C, 0x358, 0x170, 0x150, 0x154, 0x158, 0x41C}
	for r := uint32(0x600); r < 0x680; r += 4 {
		regs = append(regs, r)
	}
	return row{13, true, append(regs, 0x68)}
}

// rows is an engine's layout.
func (c *class) rows() []row {
	if c.render {
		return append(append([]row(nil), common...), row{13, false, []uint32{0xC8}}, last())
	}
	return append(append([]row(nil), common...), row{13, true, []uint32{0x200}}, last())
}

// layout writes the commands and the registers' names into state.
func (c *class) layout(put func(word int, v uint32), close bool) {
	at := 0
	for _, r := range c.rows() {
		at += r.skip
		cmd := uint32(miLoadRegs | 2*len(r.regs) - 1)
		if r.posted {
			cmd |= loadPosted
		}
		put(at, cmd)
		at++
		for _, off := range r.regs {
			put(at, c.base+off)
			at += 2
		}
	}
	if close {
		put(at, miBatchEnd)
	}
}

// fillImage makes img a context's: of space s, its ring at ring. golden is
// the engine's state to start from; nil means the context starts with what
// the engine has, and leaves the golden one behind.
func (l *lists) fillImage(img *buffer, s *deepSpace, ring uint32, golden []byte) {
	e := l.e
	put := func(word int, v uint32) { img.put(statePage*pageBytes+word*4, v) }
	get := func(word int) uint32 { return img.get(statePage*pageBytes + word*4) }
	if golden != nil {
		img.copyIn(golden)
		clear(img.pg[0].mem)
	}
	e.class.layout(put, golden == nil)
	control := maskOn(controlNoSync) | maskOff(controlNoRestore|controlNoSave|controlResource)
	if golden == nil {
		control |= controlNoRestore
	}
	put(wordControl, control)
	put(wordBatchOff, 0)
	put(wordRootHigh, uint32(s.root()>>32))
	put(wordRootLow, uint32(s.root()))
	if l.fixes != nil {
		put(wordIndirect, l.fixes.at|uint32(l.fixBytes/lineBytes))
		put(wordIndirAt, indirectAt)
	}
	put(wordMode, get(wordMode)&^modeStop|maskOff(modeStop))
	put(wordRingStart, ring)
	put(wordRingHead, 0)
	put(wordRingTail, 0)
	put(wordRingCtl, ringBytes-pageBytes|ringValid)
	if e.class.render {
		put(wordPower, e.g.Shape.power())
	}
}

// A descriptor names a context to the engine.
const (
	descValid      = 1 << 0
	descRestore    = 1 << 2 // load the image even if the context is there
	descOwn48      = 3 << 3 // addresses of its own, 48 bits
	descPrivileged = 1 << 8 // its ring may; its batches may not
	descIDShift    = 32
	descIDs        = 1 << 20
)

func descriptor(image, id uint32) uint64 {
	return uint64(id)<<descIDShift | uint64(image) | descValid | descRestore | descOwn48 | descPrivileged
}
