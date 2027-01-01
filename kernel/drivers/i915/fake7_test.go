package i915

import (
	"testing"
	"time"

	"burrow/kernel/drm"
)

// fake7 is a Haswell chip as far as this driver uses one. It is strict: what
// the documentation says must come before or after something else is checked,
// since nobody has run this on the chip yet.
type fake7 struct {
	*fakeChip
	entries map[uint32]uint32 // the global table
	room    int               // in the queue for register writes
	rings   map[uint32]*ringModel
	work    chan *class
	gone    bool // the test is over
}

// ringModel is an engine's side of it.
type ringModel struct {
	busy    bool
	dir     uint32
	quiet   bool // addresses were forgotten since the last piece of work
	stalled bool // the command before was a stop
	flushed bool // and everything written out
	locked  bool // may not turn to other work
	context uint32
	numbers uint32 // the state a context keeps: a register of the program's
}

func newChip7(t *testing.T) *fake7 {
	f := &fake7{fakeChip: newChip(t), entries: map[uint32]uint32{}, room: 64, work: make(chan *class, 8),
		rings: map[uint32]*ringModel{baseRender: {}, baseBlitter: {}}}
	f.nextPA = 1<<33 + 1<<20 // above 4 GiB: the high bits stand elsewhere
	f.regs = map[uint32]uint32{regClockCaps: 7<<16 | 13<<8 | 23, regFIFO: 64}
	go func() {
		for c := range f.work {
			f.turn(c)
		}
	}()
	t.Cleanup(func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.gone = true
		close(f.work)
	})
	return f
}

func (f *fake7) start(o Options) *GPU {
	f.t.Helper()
	if o.TableEntries == 0 {
		o.TableEntries = 512 << 10
	}
	o.HangAfter = 50 * time.Millisecond
	g, err := New(f, Models[0x0412], f.page, testLog{f.t}, o)
	if err != nil {
		f.t.Fatal(err)
	}
	f.gpu.Store(g)
	f.t.Cleanup(func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, e := range f.errs {
			f.t.Error(e)
		}
	})
	return g
}

// card7 is a device of the fake chip with a program.
func card7(t *testing.T) (*fake7, *GPU, *drm.Device, *prog) {
	t.Helper()
	f := newChip7(t)
	g := f.start(Options{ID: 0x0412, Revision: 6})
	drm.NewMemory = func(n int64) (drm.Memory, error) { return f.memory(int(n / pageBytes)), nil }
	return f, g, drm.New(g, 0, nil), &prog{t: t, f: f.fakeChip}
}

func (f *fake7) awake() bool { return f.regs[regAwakeGT]&wakeKernel != 0 }

func (f *fake7) asleep(off uint32, what string) {
	if off < fifoReaches && off != regWakeGT && off != regReset && !f.awake() {
		f.wrong("register %#x %s while the chip sleeps", off, what)
	}
}

func (f *fake7) R32(off uint32) uint32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asleep(off, "read")
	switch {
	case off == regFIFO:
		f.room = 64
	case off == regRestTime && !f.awake() && f.regs[baseRender+ringMaxIdle] == idleCount:
		f.regs[off]++
	}
	if f.lit {
		f.shine(off)
	}
	return f.regs[off]
}

func (f *fake7) W64(off uint32, _ uint64) { f.wrong("a write of 64 bits to %#x", off) }

func (f *fake7) W32(off, v uint32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asleep(off, "written")
	if off < fifoReaches {
		if f.room--; f.room < 0 {
			f.wrong("the write to %#x is lost: no room", off)
		}
	}
	switch {
	case off >= tableBase7:
		f.entries[(off-tableBase7)/entryBytes7] = v
	case off == regWakeGT && !f.deaf:
		f.regs[regAwakeGT] = f.regs[regAwakeGT]&^(v>>16) | v&(v>>16)
	case off == regReset:
		f.reset(v)
	case off == regGTPending:
		f.regs[off] &^= v
	case off == regClockAsk:
		f.regs[off], f.regs[regClockNow] = v, v>>24<<7
	default:
		for i := range gen7Classes {
			if c := &gen7Classes[i]; off >= c.base && off < c.base+0x1000 {
				f.ringWrite(c, off-c.base, v)
				return
			}
		}
		f.regs[off] = v
	}
}

func (f *fake7) reset(parts uint32) {
	if f.undead {
		f.regs[regReset] = parts
		return
	}
	for i := range gen7Classes {
		c := &gen7Classes[i]
		if parts&(resetEverything|c.resetBit) == 0 {
			continue
		}
		for _, off := range []uint32{ringHead, ringTail, ringCtl, ringStart, ringMode, ringGfxMode, ringDirBase, ringDirValid, ringSync, ringSleep} {
			f.regs[c.base+off] = 0
		}
		f.regs[c.base+ringIRQMask] = ^uint32(0)
		f.regs[c.base+ringMaxIdle] = 0x40
		*f.rings[c.base] = ringModel{}
	}
}

func (f *fake7) ringWrite(c *class, off, v uint32) {
	at := c.base + off
	m := f.rings[c.base]
	valid := f.regs[c.base+ringCtl]&ringValid != 0
	switch off {
	case ringGfxMode, ringMode, ringSleep, ringSync:
		f.regs[at] = f.regs[at]&^(v>>16) | v&(v>>16)
		if off == ringMode && v == maskOn(modeStop) && !m.busy {
			f.regs[at] |= modeIdle
		}
		if off == ringSync {
			f.regs[at] &^= syncFlush | syncForgets
		}
	case ringStart:
		if valid {
			f.wrong("%s: the ring moves while it runs", c.name)
		}
		f.regs[at] = v
	case ringDirBase:
		f.regs[at], m.dir = v, v
	case ringCtl:
		if v&ringValid != 0 && (f.regs[c.base+ringHead] != 0 || f.regs[c.base+ringTail] != 0 || f.regs[c.base+ringStart] == 0) {
			f.wrong("%s: started with a ring that is not empty", c.name)
		}
		f.regs[at] = v
	case ringTail:
		if v%8 != 0 || v >= ringBytes7 {
			f.wrong("%s: tail %#x", c.name, v)
		}
		f.regs[at] = v
		if valid && v != f.regs[c.base+ringHead] && !m.busy && !f.gone {
			m.busy = true
			f.work <- c
		}
	default:
		f.regs[at] = v
	}
}

// at7 is the memory behind an entry.
func (f *fake7) at7(e uint32) []byte {
	return f.mem[uint64(e&^(pageBytes-1))|uint64(e&entryHighBits)<<highShift]
}

func (f *fake7) global7(at uint32) []byte {
	e := f.entries[at/pageBytes]
	m := f.at7(e)
	if e&entryPresent == 0 || m == nil {
		f.wrong("global address %#x is not mapped", at)
		return make([]byte, 64)
	}
	return m[at%pageBytes:]
}

// own7 is the word at a program's address.
func (f *fake7) own7(m *ringModel, va uint32) []byte {
	const directory = 0xFF0
	if va>>flatBits != 0 {
		f.wrong("address %#x is past the last", va)
		return make([]byte, 64)
	}
	pde := f.entries[m.dir>>10/entryBytes7+va>>22]
	table := f.mem[uint64(pde&^(pageBytes-1))|uint64(pde&directory)<<highShift]
	if pde&entryPresent == 0 || table == nil {
		f.wrong("address %#x has no table", va)
		return make([]byte, 64)
	}
	e := loadWord(table[va>>12&1023*entryBytes7:])
	p := f.at7(e)
	if e&entryPresent == 0 || e&entryShared == 0 || p == nil {
		f.wrong("address %#x has no page: entry %#x", va, e)
		return make([]byte, 64)
	}
	return p[va%pageBytes:]
}

// raise7 interrupts, and has let go of f.mu meanwhile.
func (f *fake7) raise7(c *class) {
	bit := uint32(irqUser) << c.irqShift
	if f.regs[c.base+ringIRQMask]&bit != 0 {
		return
	}
	heard := f.regs[regGTMask]&bit == 0 && f.regs[regGTEnable]&bit != 0 && f.regs[regChipEnable]&chipMaster != 0
	if f.lost > 0 {
		f.lost--
		return
	}
	f.regs[regGTPending] |= bit
	if g := f.gpu.Load(); g != nil && heard {
		f.mu.Unlock()
		g.Interrupt()
		f.mu.Lock()
	}
}
