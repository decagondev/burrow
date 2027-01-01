// Package i915 drives Intel's graphics: Gen9's, Skylake's to Comet Lake's
// (W61-S06), and Haswell's (W61-S08, gen7.go): the chip is woken, its
// address table and the page tables of contexts are kept here, and its
// render and copy engines run contexts' work, which ends with a number
// written to memory and an interrupt. Work that never ends is stopped by a
// reset of its engine, and only its own context pays for it. The screen,
// if the console is on it, is display/'s (W61-S09): never its mode, which
// is the firmware's. Register values follow Linux's i915
// (MIT licence), which the files name. Docs: ADR-0023, docs/04-plan/waves/WAVE-61-bare-metal.md.
package i915

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"burrow/kernel/drivers/i915/display"
	"burrow/kernel/drm"
)

// Log is where the driver says what happened (klog.Logger).
type Log interface {
	Infof(format string, a ...any)
	Warnf(format string, a ...any)
	Errorf(format string, a ...any)
}

// GPU is a set-up chip.
type GPU struct {
	Model Model
	Shape Shape

	gen     gen
	regs    Regs
	log     Log
	pages   *pages
	table   *table
	engines []*Engine
	clock   *clock
	screen  *display.Screen // nil: the console is not on it
	common  *room           // every program's, on a chip with one for all
	// HangAfter is how long one piece of work may take.
	hangAfter time.Duration

	opts    Options
	ticks   uint32        // a second of the engines' clock for programs
	placeMu sync.Mutex    // which buffer is where (places.go); before every other lock but a program context's
	resetMu sync.Mutex    // one reset at a time
	ids     atomic.Uint32 // contexts' numbers
	missed  atomic.Uint64 // pieces of work whose end came without an interrupt
	resets  atomic.Uint64
	benches atomic.Uint32 // gputest's
	dead    atomic.Bool   // the chip did not come back from a reset
}

// Options are what differs between a PC and a test.
type Options struct {
	TableEntries int           // the global address table's size
	HangAfter    time.Duration // 0: hangDefault
	ID           uint16        // what the PC says the chip is, for programs
	Revision     uint8
	Unique       string // its place: "pci:0000:00:02.0"
	Bus          drm.Bus
}

const (
	hangDefault = 5 * time.Second
	wakeWait    = 50 * time.Millisecond
	pollEvery   = 10 * time.Microsecond
)

// New wakes the chip and starts its engines. Interrupt must be called for
// each of its interrupts from then on.
func New(r Regs, model Model, dma DMAPage, log Log, o Options) (*GPU, error) {
	g := &GPU{Model: model, gen: model.Family.gen(), log: log, pages: &pages{more: dma}, hangAfter: o.HangAfter, opts: o}
	g.regs = g.gen.registers(r)
	r = g.regs
	if g.hangAfter == 0 {
		g.hangAfter = hangDefault
	}
	if err := g.wake(); err != nil {
		return nil, err
	}
	g.Shape = g.gen.shape(r, model)
	if g.Shape.Total() == 0 {
		return nil, errors.New("i915: no execution units")
	}
	g.ticks = g.gen.ticks(r)
	g.gen.maskAll(g)
	if err := g.resetChip(resetEverything); err != nil {
		return nil, err
	}
	var err error
	if g.table, err = newTable(r, g.pages, g.gen.entries(), o.TableEntries); err != nil {
		return nil, err
	}
	if err = g.gen.spaces(g); err != nil {
		return nil, err
	}
	if g.gen.shared() {
		if g.common, err = g.newRoom(); err != nil {
			return nil, err
		}
	}
	g.gen.setup(g)
	g.clock = g.newClock()
	classes := g.gen.classes()
	for i := range classes {
		e, err := newEngine(g, &classes[i])
		if err != nil {
			return nil, err
		}
		g.engines = append(g.engines, e)
	}
	g.gen.listen(g)
	return g, nil
}

// wake asks for every part, and lets go of it after the last work (power.go).
func (g *GPU) wake() error {
	for _, w := range g.gen.wells() {
		g.regs.W32(w.ask, maskOff(0xFFFF))
		if !g.wait(w.awake, wakeKernel, 0, wakeWait) {
			return fmt.Errorf("i915: register %#x reads %#x: the chip does not answer", w.awake, g.regs.R32(w.awake))
		}
		g.regs.W32(w.ask, maskOn(wakeKernel))
		if !g.wait(w.awake, wakeKernel, wakeKernel, wakeWait) {
			return fmt.Errorf("i915: the part behind register %#x does not wake", w.ask)
		}
	}
	g.gen.awake(g)
	return nil
}

// wait is true once the register's bits of mask are want.
func (g *GPU) wait(reg, mask, want uint32, most time.Duration) bool {
	for end := time.Now().Add(most); ; {
		if g.regs.R32(reg)&mask == want {
			return true
		}
		if time.Now().After(end) {
			return g.regs.R32(reg)&mask == want
		}
		pause(pollEvery)
	}
}

// pause waits a short time without giving the processor away.
func pause(d time.Duration) {
	for end := time.Now().Add(d); time.Now().Before(end); {
	}
}

func (g *GPU) change(cs []change) {
	for _, c := range cs {
		g.regs.W32(c.reg, g.regs.R32(c.reg)&^c.clear|c.set)
	}
}

// Interrupt takes what the engines have to say; true if it was ours.
func (g *GPU) Interrupt() bool { return g.gen.interrupt(g) }

// Engines are the chip's, the render engine first.
func (g *GPU) Engines() []*Engine { return g.engines }

func (g *GPU) String() string {
	return fmt.Sprintf("%s (%s, %s), %v, %v", g.Model.Name, g.Model.Family, g.gen.name(), g.Shape, g.clock)
}

// size is how many bytes a set of addresses has.
func (g *GPU) size() uint64 { return 1 << g.gen.spaceBits() }
