package i915

import (
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeChip is a Gen9 chip as far as this driver uses one: it reads context
// images and rings through the address tables and carries out the commands.
type fakeChip struct {
	t   *testing.T
	gpu atomic.Pointer[GPU]

	mu      sync.Mutex
	regs    map[uint32]uint32
	table   map[uint32]uint64
	mem     map[uint64][]byte
	nextPA  uint64
	submits map[uint32][]uint32 // what went to each engine's ports so far
	stuck   map[uint32]bool     // engines in work that does not end
	lost    int                 // interrupts to forget
	deaf    bool                // does not wake
	undead  bool                // does not reset
	allowed map[uint64]bool     // contexts seen
	jobs    chan job
	lit     bool // a screen: screen_test.go
	errs    []string
}

type job struct {
	c *class
	d uint64
}

func newChip(t *testing.T) *fakeChip {
	f := &fakeChip{t: t, regs: map[uint32]uint32{}, table: map[uint32]uint64{}, mem: map[uint64][]byte{}, nextPA: 1 << 32,
		submits: map[uint32][]uint32{}, stuck: map[uint32]bool{}, jobs: make(chan job, 8)}
	f.regs[regClockCaps], f.regs[regRestPlace] = 7<<16|7<<8|23, 1
	f.regs[regFuse2] = 1<<fuseSliceShift | 0x8<<fuseSubsliceOff
	go func() {
		for j := range f.jobs {
			f.run(j)
		}
	}()
	t.Cleanup(func() { close(f.jobs) })
	return f
}

func (f *fakeChip) page() (uint64, []byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextPA += 2 * pageBytes // never next to each other
	f.mem[f.nextPA] = make([]byte, pageBytes)
	return f.nextPA, f.mem[f.nextPA], nil
}

// wrong notes a mistake of the driver's.
func (f *fakeChip) wrong(format string, a ...any) { f.errs = append(f.errs, fmt.Sprintf(format, a...)) }

func (f *fakeChip) R32(off uint32) uint32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	if off == regRestTime && f.sleeps() {
		f.regs[off]++
	}
	if f.lit {
		f.shine(off)
	}
	return f.regs[off]
}

// sleeps: nothing asks it to be awake, and every engine knows when it is idle.
func (f *fakeChip) sleeps() bool {
	for _, w := range gen9Wells {
		if f.regs[w.awake]&wakeKernel != 0 {
			return false
		}
	}
	return f.regs[baseRender+ringMaxIdle] == idleCount && f.regs[baseBlitter+ringMaxIdle] == idleCount
}

func (f *fakeChip) W64(off uint32, v uint64) { f.mu.Lock(); f.table[off-tableBase] = v; f.mu.Unlock() }

func (f *fakeChip) W32(off, v uint32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, w := range gen9Wells {
		if off == w.ask && !f.deaf {
			f.regs[w.awake] = f.regs[w.awake]&^(v>>16) | v&(v>>16)
		}
	}
	switch off {
	case regReset:
		if f.undead {
			f.regs[off] = v
			return
		}
		for i := range gen9Classes {
			if c := &gen9Classes[i]; v&(resetEverything|c.resetBit) != 0 {
				f.stuck[c.base] = false
				f.regs[c.base+ringGfxMode] = 0
				f.regs[c.base+ringIRQMask] = ^uint32(0)
				f.regs[c.base+ringResetCtl] = 0
				f.regs[c.base+ringMaxIdle] = 0x40
			}
		}
		return
	case regGTIRQ + bankPending:
		f.regs[off] &^= v
		return
	}
	if off == regClockAsk {
		f.regs[regClockNow] = v
	}
	for i := range gen9Classes {
		if f.engineWrite(&gen9Classes[i], off, v) {
			return
		}
	}
	f.regs[off] = v
}

func (f *fakeChip) engineWrite(c *class, off, v uint32) bool {
	switch off - c.base {
	case ringGfxMode, ringMode:
		f.regs[off] = f.regs[off]&^(v>>16) | v&(v>>16)
		if v == maskOn(modeStop) {
			f.regs[off] |= modeIdle
		}
	case ringResetCtl:
		if v == maskOn(resetRequest) {
			f.regs[off] |= resetReady
		}
	case ringSubmit:
		if f.regs[regAwakeRender]&wakeKernel == 0 {
			f.wrong("%s: work for a chip that sleeps", c.name)
		}
		s := append(f.submits[c.base], v)
		if len(s) == 4 {
			if s[0]|s[1] != 0 {
				f.wrong("%s: the second port got %#x %#x", c.name, s[0], s[1])
			}
			f.jobs <- job{c, uint64(s[2])<<32 | uint64(s[3])}
			s = nil
		}
		f.submits[c.base] = s
	default:
		return false
	}
	return true
}

// global is the word at a global address.
func (f *fakeChip) global(at uint32) []byte {
	e := f.table[at/pageBytes*entryBytes]
	if e&entryPresent == 0 {
		f.wrong("global address %#x is not mapped", at)
		return make([]byte, 8)
	}
	return f.mem[e&entryAddr][at%pageBytes:]
}

// own is the word at a context's address.
func (f *fakeChip) own(root, va uint64, write bool) []byte {
	t := root
	var e uint64
	for l := range levels {
		e = le.Uint64(f.mem[t][index(va, l)*entryBytes:])
		if e&entryPresent == 0 {
			f.wrong("address %#x goes out as it is (PIT-234)", va)
			return make([]byte, 8)
		}
		t = e & entryAddr
	}
	if write && e&entryWrite == 0 {
		return make([]byte, 8) // the write is lost
	}
	return f.mem[t][va%pageBytes:]
}

// run is one context's turn.
func (f *fakeChip) run(j job) {
	f.mu.Lock()
	image := uint32(j.d) &^ (pageBytes - 1)
	state := func(word int) []byte { return f.global(image + statePage*pageBytes + uint32(word)*4) }
	if f.regs[j.c.base+ringGfxMode]&gfxRunLists == 0 {
		f.wrong("%s: work for an engine that is not started", j.c.name)
	}
	f.report(j, eventIdleActive)
	x := &runner{f: f, c: j.c, root: uint64(loadWord(state(wordRootHigh)))<<32 | uint64(loadWord(state(wordRootLow))), image: image}
	start, head, tail := loadWord(state(wordRingStart)), loadWord(state(wordRingHead)), loadWord(state(wordRingTail))
	for head != tail && !x.hung {
		n := x.command(func(i int) uint32 { return loadWord(f.global(start + (head+uint32(i)*4)%ringBytes)) })
		head = (head + uint32(n)*4) % ringBytes
	}
	if x.hung {
		f.stuck[j.c.base] = true
		f.mu.Unlock()
		return
	}
	storeWord(state(wordRingHead), head)
	f.report(j, eventComplete|eventActiveIdle)
	f.raise(j.c, irqSwitch)
}

func (f *fakeChip) report(j job, ev uint32) {
	at := f.regs[j.c.base+ringStatusPage]
	n := (loadWord(f.global(at+statusWriteAt)) + 1) % statusEntries
	storeWord(f.global(at+statusEventsAt+n*8), ev)
	storeWord(f.global(at+statusEventsAt+n*8+4), uint32(j.d>>32))
	storeWord(f.global(at+statusWriteAt), n)
}

// raise interrupts, and lets go of f.mu.
func (f *fakeChip) raise(c *class, bit uint32) {
	f.regs[regGTIRQ+bankPending] |= bit << c.irqShift
	f.regs[regMasterIRQ] |= masterRender
	heard := f.regs[regMasterIRQ]&masterEnable != 0 && f.regs[c.base+ringIRQMask]&(bit<<c.irqShift) == 0
	if f.lost > 0 {
		f.lost--
		heard = false
		f.regs[regGTIRQ+bankPending] = 0
	}
	f.mu.Unlock()
	if g := f.gpu.Load(); g != nil && heard {
		g.Interrupt()
	}
}

// hangInTests is how long the made-up chip may take. It is a goroutine: on
// one CPU, with three other packages' tests on it (make go-kernel-tests on
// Burrow), 50 ms pass without its turn coming.
func hangInTests() time.Duration {
	if runtime.NumCPU() == 1 {
		return 400 * time.Millisecond
	}
	return 50 * time.Millisecond
}

func (f *fakeChip) start(o Options) *GPU {
	f.t.Helper()
	if o.TableEntries == 0 {
		o.TableEntries = 1 << 20
	}
	if o.HangAfter == 0 {
		o.HangAfter = hangInTests()
	}
	g, err := New(f, Models[0x3E9B], f.page, testLog{f.t}, o)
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

type testLog struct{ t *testing.T }

func (l testLog) Infof(f string, a ...any)  { l.t.Logf(f, a...) }
func (l testLog) Warnf(f string, a ...any)  { l.t.Logf("warn: "+f, a...) }
func (l testLog) Errorf(f string, a ...any) { l.t.Logf("error: "+f, a...) }
