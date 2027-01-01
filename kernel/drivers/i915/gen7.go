package i915

// gen7.go - Haswell's graphics (W61-S08), as gen.go's questions have it:
// one part that sleeps by itself, one set of addresses for all programs
// (gen7space.go), and a ring for each engine, whose contexts the driver
// changes itself (ring7.go). Written from Linux's i915 and tried on a model
// of the chip (fake7_test.go).

import (
	"sync"
	"time"

	"burrow/kernel/drivers/i915/display"
)

type gen7 struct{ space *flatSpace }

func (*gen7) name() string { return "Gen7.5" }

// fifo is the chip's registers behind a queue for writes: one too many is
// lost (Linux's __gen6_gt_wait_for_fifo).
type fifo struct {
	Regs
	mu   sync.Mutex
	left uint32 // writes that fit for sure
}

const (
	fifoSteps   = 50      // looks for room
	fifoReaches = 0x40000 // registers from here on are not behind it
	awakeWait   = 500 * time.Microsecond
)

func (*gen7) registers(r Regs) Regs { return &fifo{Regs: r} }

func (f *fifo) W32(off, v uint32) {
	if off < fifoReaches {
		f.mu.Lock()
		for i := 0; f.left <= fifoSpare && i < fifoSteps; i++ {
			if f.left = f.Regs.R32(regFIFO) & fifoMask; f.left <= fifoSpare {
				pause(pollEvery)
			}
		}
		f.left -= min(f.left, 1)
		f.mu.Unlock()
	}
	f.Regs.W32(off, v)
}

var gen7Wells = []well{{regWakeGT, regAwakeGT}}

func (*gen7) wells() []well { return gen7Wells }

func (*gen7) awake(g *GPU) {
	if !g.wait(regThreadsAwake, threadsMask, 0, awakeWait) {
		g.log.Warnf("i915: a part of the chip is still asleep (%#x)", g.regs.R32(regThreadsAwake))
	}
}

// shape: the chip's number says what Intel sold it with, but for the units.
func (*gen7) shape(r Regs, m Model) Shape {
	units := 10
	switch r.R32(regUnits) >> unitsShift & unitsMask {
	case 1:
		units = 8
	case 2:
		units = 6
	}
	s := Shape{Slices: 1, Subslices: 1, most: most{1, 1, units}}
	if m.GT >= 2 {
		s.Subslices, s.most.subslices = 3, 2
	}
	if m.GT >= 3 {
		s.Slices, s.most.slices = 3, 2
	}
	for i := range s.most.slices {
		for j := range s.most.subslices {
			s.Units[i][j] = 1<<units - 1
		}
	}
	return s
}

func (*gen7) ticks(Regs) uint32 { return 12_500_000 }

func (*gen7) entries() tableForm {
	return tableForm{base: tableBase7, bar: barBytes7, entry: entryBytes7, encode: func(pa uint64) uint64 { return uint64(entry7(pa)) }}
}

// tableEntries: bits 9:8 are its size in MiB.
func (*gen7) tableEntries(ctl uint32) int {
	const shift, mask = 8, 3
	return int(ctl>>shift&mask) << 20 / entryBytes7
}

func (*gen7) screen() display.Generation { return display.Haswell }

func (*gen7) shownEntry(pa uint64) uint64 { return uint64(entry7(pa) &^ entryShared) }

func (*gen7) speeds() speeds {
	return speeds{mhz: 50, parts: 1, steps: 1, askAt: 24, lowAt: 16, nowAt: 7, nowMask: 0x7F, rest: gen7Rest}
}

var gen7Classes = []class{
	{name: "render", base: baseRender, render: true, resetBit: resetRender, irqShift: irqRenderShift},
	{name: "copy", base: baseBlitter, resetBit: resetBlitter, irqShift: irqBlitShift7},
}

func (*gen7) classes() []class             { return gen7Classes }
func (n *gen7) way(e *Engine) (way, error) { return newRing7(e, n.space.dir) }

func (n *gen7) spaces(g *GPU) (err error) {
	n.space, err = newFlatSpace(g.pages, g.table)
	return err
}

func (n *gen7) newSpace(*GPU) (Space, error) { return n.space, nil }
func (*gen7) spaceBits() int                 { return flatBits }
func (*gen7) shared() bool                   { return true }

// answer: programs have addresses of their own only as against the
// kernel's, the driver picks them, and a context's state is not kept from
// the next one's sight.
func (*gen7) answer(q int32) (int32, bool) {
	const askPlacing, notTheKernels = 37, 1
	switch q {
	case askOwnAddresses:
		return notTheKernels, true
	case askPlacing, askIsolation:
		return 0, true
	}
	return 0, false
}

// testPlaces: below what programs get (lowestPlace), and each bench its own.
func (*gen7) testPlaces(n uint32) testPlaces {
	const first, each, benches, nobodys = 1 << 20, 2 * pageBytes, 1024, 15 << 20
	at := uint64(first + n%benches*each)
	return testPlaces{batch: at, data: at + pageBytes, stray: nobodys}
}

func (*gen7) store(va uint64, v uint32) []uint32 { return []uint32{miStore7, 0, uint32(va), v} }
func (*gen7) jump(va uint64) []uint32 {
	return []uint32{miBatch7 | batchOwn | batchBound, uint32(va)}
}

// tellsErrors: Linux does not listen for what Haswell says of nonsense, so
// the watch finds it.
func (*gen7) tellsErrors() bool { return false }

func (*gen7) setup(g *GPU) {
	const regLowerSlice = 0x2214 // a program may ask whether the second slice is there
	g.regs.W32(regRC6Control, 0)
	g.regs.W32(regLowerSlice, g.Shape.Slices>>1)
	g.change(changes7)
}

// maskAll keeps every interrupt back, the screen's and the hub's too.
func (*gen7) maskAll(g *GPU) {
	const pending, enable = 4, 8
	for _, b := range irqBanks7 {
		g.regs.W32(b, ^uint32(0))
		g.regs.W32(b+enable, 0)
		g.regs.W32(b+pending, ^uint32(0))
		g.regs.W32(b+pending, ^uint32(0)) // two can wait
	}
}

func (*gen7) listen(g *GPU) {
	const both = irqUser<<irqRenderShift | irqUser<<irqBlitShift7
	g.regs.W32(regGTMask, ^uint32(both))
	g.regs.W32(regGTEnable, both)
	g.regs.W32(regChipEnable, chipMaster)
}

// interrupt takes what the engines have to say; true if it was ours.
func (*gen7) interrupt(g *GPU) bool {
	r := g.regs
	r.W32(regChipEnable, 0)
	bits := r.R32(regGTPending)
	if bits != 0 {
		r.W32(regGTPending, bits)
	}
	r.W32(regChipEnable, chipMaster)
	for _, e := range g.engines {
		if bits>>e.class.irqShift&irqUser != 0 {
			e.look(true)
		}
	}
	return bits != 0
}

// fault takes the last one the chip noted for an engine.
func (*gen7) fault(g *GPU, c *class) (fault, bool) {
	reg := uint32(regFaultRender)
	if !c.render {
		reg = regFaultBlitter
	}
	v := g.regs.R32(reg)
	if v&faultValid == 0 {
		return fault{}, false
	}
	g.regs.W32(reg, v&^faultValid)
	g.regs.R32(reg)
	return fault{addr: uint64(v &^ (pageBytes - 1)), global: v&faultGlobal7 != 0, typ: v >> 1 & 3}, true
}

// forget waits until the piece of work each engine is at is over: the next
// starts by forgetting every address. The chip has no other way.
func (*gen7) forget(g *GPU) {
	for _, e := range g.engines {
		e.mu.Lock()
		done := e.done()
		var at *work
		for _, w := range e.running {
			if int32(done-w.seq) < 0 {
				at = w
				break
			}
		}
		e.mu.Unlock()
		if at != nil {
			<-at.fence.Done()
		}
	}
}
