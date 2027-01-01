// Package i915 drives Intel's Gen9 graphics, Skylake's to Comet Lake's
// (W61-S06): the chip is woken and kept awake, its address table and the
// page tables of each context are kept here, and its render and copy
// engines run contexts' work, which ends with a number written to memory
// and an interrupt. Work that never ends is stopped by a reset of its
// engine, and only its own context pays for it. Never touches the screen:
// that is the firmware's until W61-S09. Register values follow Linux's i915
// (MIT licence), which the files name. Docs: ADR-0023, docs/04-plan/waves/WAVE-61-bare-metal.md.
package i915

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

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

	regs    Regs
	log     Log
	pages   *pages
	table   *table
	none    *nowhere
	engines []*Engine
	clock   *clock
	// HangAfter is how long one piece of work may take.
	hangAfter time.Duration

	opts    Options
	ticks   uint32        // a second of the engines' clock for programs
	placeMu sync.Mutex    // which buffer is where (places.go); before every other lock but a program context's
	resetMu sync.Mutex    // one reset at a time
	ids     atomic.Uint32 // contexts' numbers
	missed  atomic.Uint64 // pieces of work whose end came without an interrupt
	resets  atomic.Uint64
	dead    atomic.Bool // the chip did not come back from a reset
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
	g := &GPU{Model: model, regs: r, log: log, pages: &pages{more: dma}, hangAfter: o.HangAfter, opts: o}
	if g.hangAfter == 0 {
		g.hangAfter = hangDefault
	}
	if err := g.wake(); err != nil {
		return nil, err
	}
	g.Shape = readShape(r)
	if g.Shape.Total() == 0 {
		return nil, errors.New("i915: no execution units")
	}
	g.ticks = ticks(r)
	g.maskAll()
	if err := g.resetChip(resetEverything); err != nil {
		return nil, err
	}
	var err error
	if g.table, err = newTable(r, g.pages, o.TableEntries); err != nil {
		return nil, err
	}
	if g.none, err = newNowhere(g.pages); err != nil {
		return nil, err
	}
	g.setup()
	g.clock = g.newClock()
	for i := range classes {
		e, err := newEngine(g, &classes[i])
		if err != nil {
			return nil, err
		}
		g.engines = append(g.engines, e)
	}
	g.listen()
	return g, nil
}

// wells are the chip's parts that sleep by themselves, by the registers
// that ask each to stay awake and say that it is.
var wells = [...]struct{ ask, awake uint32 }{
	{regWakeGT, regAwakeGT}, {regWakeRender, regAwakeRender}, {regWakeMedia, regAwakeMedia},
}

// wake asks for every part, and lets go of it after the last work (power.go).
func (g *GPU) wake() error {
	for _, w := range wells {
		g.regs.W32(w.ask, maskOff(0xFFFF))
		if !g.wait(w.awake, wakeKernel, 0, wakeWait) {
			return fmt.Errorf("i915: register %#x reads %#x: the chip does not answer", w.awake, g.regs.R32(w.awake))
		}
		g.regs.W32(w.ask, maskOn(wakeKernel))
		if !g.wait(w.awake, wakeKernel, wakeKernel, wakeWait) {
			return fmt.Errorf("i915: the part behind register %#x does not wake", w.ask)
		}
	}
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

// setup is what a full reset undoes, but for the engines.
func (g *GPU) setup() {
	r := g.regs
	r.W32(regRC6Control, 0)
	r.W32(regRC6State, 0)
	r.W32(regPowerGate, 0)
	a := attributes()
	r.W32(regPATLow, uint32(a))
	r.W32(regPATHigh, uint32(a>>32))
	r.W32(regTLBEntries, tlbEntriesGen9)
	r.W32(regTableCache, 0)
	g.change(chipChanges(g.Model.Family, g.Shape))
}

// maskAll keeps every interrupt back, the screen's too.
func (g *GPU) maskAll() {
	g.regs.W32(regMasterIRQ, 0)
	banks := append([]uint32(nil), displayBanks[:]...)
	for i := range uint32(gtBanks) {
		banks = append(banks, regGTIRQ+i*0x10)
	}
	for _, b := range banks {
		g.regs.W32(b+bankMask, ^uint32(0))
		g.regs.W32(b+bankEnable, 0)
		g.regs.W32(b+bankPending, ^uint32(0))
		g.regs.W32(b+bankPending, ^uint32(0)) // two can wait
	}
}

// listen lets the engines' interrupts through.
func (g *GPU) listen() {
	const each = irqUser | irqError | irqSwitch
	const both = each<<irqRenderShift | each<<irqBlitShift
	g.regs.W32(regGTIRQ+bankMask, ^uint32(both))
	g.regs.W32(regGTIRQ+bankEnable, both)
	g.regs.W32(regMasterIRQ, masterEnable)
}

// Interrupt takes what the engines have to say; true if it was ours.
func (g *GPU) Interrupt() bool {
	r := g.regs
	master := r.R32(regMasterIRQ) &^ masterEnable
	r.W32(regMasterIRQ, 0)
	var bits uint32
	if master&(masterRender|masterBlitter) != 0 {
		bits = r.R32(regGTIRQ + bankPending)
		r.W32(regGTIRQ+bankPending, bits)
	}
	r.W32(regMasterIRQ, masterEnable)
	for _, e := range g.engines {
		if bits>>e.class.irqShift&(irqUser|irqError|irqSwitch) != 0 {
			e.look(true)
		}
		if bits>>e.class.irqShift&irqError != 0 {
			e.failed()
		}
	}
	return master != 0
}

// Engines are the chip's, the render engine first.
func (g *GPU) Engines() []*Engine { return g.engines }

func (g *GPU) String() string {
	return fmt.Sprintf("%s (%s, Gen9), %v, %v", g.Model.Name, g.Model.Family, g.Shape, g.clock)
}
