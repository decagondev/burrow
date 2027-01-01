package i915

// gen9.go - Skylake's to Comet Lake's graphics, as gen.go's questions have
// it: three parts that sleep by themselves, 48 bits of addresses for every
// program through tables of their own (space.go), work given as lists of
// contexts (lists.go).

import (
	"time"

	"burrow/kernel/drivers/i915/display"
)

type gen9 struct {
	none *nowhere
}

func (*gen9) name() string          { return "Gen9" }
func (*gen9) registers(r Regs) Regs { return r }

var gen9Wells = []well{{regWakeGT, regAwakeGT}, {regWakeRender, regAwakeRender}, {regWakeMedia, regAwakeMedia}}

func (*gen9) wells() []well { return gen9Wells }
func (*gen9) awake(*GPU)    {}

func (*gen9) shape(r Regs, _ Model) Shape { return readShape(r) }

func (*gen9) entries() tableForm {
	return tableForm{base: tableBase, bar: barBytes, entry: entryBytes, encode: func(pa uint64) uint64 { return pa | entryPresent }}
}

// tableEntries: bits 7:6 are the power of two that is its size in MiB.
func (*gen9) tableEntries(ctl uint32) int {
	const shift, mask = 6, 3
	n := ctl >> shift & mask
	if n == 0 {
		return 0
	}
	return 1 << n << 20 / entryBytes
}

var gen9Classes = []class{
	{"render", baseRender, true, resetRender, irqRenderShift, regMocsRender, regForgetRender},
	{"copy", baseBlitter, false, resetBlitter, irqBlitShift, regMocsBlitter, regForgetBlitter},
}

func (*gen9) classes() []class           { return gen9Classes }
func (*gen9) way(e *Engine) (way, error) { return newLists(e) }

func (*gen9) screen() display.Generation { return display.Gen9 }

func (*gen9) shownEntry(pa uint64) uint64 { return pa | entryPresent }

func (*gen9) speeds() speeds {
	return speeds{mhz: 50, parts: 3, steps: 3, askAt: 23, lowAt: 14, nowAt: 23, nowMask: 0x1FF, place: true, rest: gen9Rest}
}

// gen9Rest lets the chip sleep.
func gen9Rest(g *GPU) []setting {
	rate := uint32(54 << 16)
	if g.Model.Family == skylake {
		rate *= 2 // WaRsDoubleRc6WrlWithCoarsePowerGating
	}
	return []setting{{0xA09C, rate}, {0xA0A8, 125000}, {0xA0AC, 25},
		{0xC3E4, 10}, {0xA0B0, 0}, {0xA0C4, 250}, {0xA0C8, 250}, {0xA0B8, 37500},
		{regRC6Control, 1<<31 | 1<<18 | 1<<27}, {regPowerGate, 3}}
}

func (n *gen9) spaces(g *GPU) (err error) { n.none, err = newNowhere(g.pages); return err }

func (n *gen9) newSpace(g *GPU) (Space, error) {
	s, err := newSpace(g.pages, n.none)
	if err != nil {
		return nil, err
	}
	return s, nil
}

func (*gen9) spaceBits() int { return spaceBits }
func (*gen9) shared() bool   { return false }

// answer: nothing but what every chip here says.
func (*gen9) answer(int32) (int32, bool) { return 0, false }

// testPlaces: each has addresses of its own; high ones, so that all four
// levels are used.
func (*gen9) testPlaces(uint32) testPlaces {
	return testPlaces{batch: 0x10_0000, data: 0x1234_5600_0000, stray: 0x7777_0000_0000}
}

func (*gen9) store(va uint64, v uint32) []uint32 { return storeWord32(va, v) }
func (*gen9) jump(va uint64) []uint32            { return jumpTo(va) }
func (*gen9) tellsErrors() bool                  { return true }

// setup is what a full reset undoes, but for the engines.
func (*gen9) setup(g *GPU) {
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
func (*gen9) maskAll(g *GPU) {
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
func (*gen9) listen(g *GPU) {
	const each = irqUser | irqError | irqSwitch
	const both = each<<irqRenderShift | each<<irqBlitShift
	g.regs.W32(regGTIRQ+bankMask, ^uint32(both))
	g.regs.W32(regGTIRQ+bankEnable, both)
	g.regs.W32(regMasterIRQ, masterEnable)
}

// interrupt takes what the engines have to say; true if it was ours.
func (*gen9) interrupt(g *GPU) bool {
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

// fault takes the last one the chip noted.
func (*gen9) fault(g *GPU, _ *class) (fault, bool) {
	v := g.regs.R32(regFault)
	if v&faultValid == 0 {
		return fault{}, false
	}
	lo, hi := g.regs.R32(regFaultAddr), g.regs.R32(regFaultAddrHigh)
	g.regs.W32(regFault, v&^faultValid)
	g.regs.R32(regFault)
	return fault{addr: uint64(hi&faultHighBits)<<44 | uint64(lo)<<12, global: hi&faultGlobal != 0, typ: v >> 1 & 3}, true
}

// ticks is how fast regTime counts.
func (*gen9) ticks(r Regs) uint32 {
	src := r.R32(regTimeSource)
	if src&timeDivided == 0 {
		return timeCrystal >> (timeShiftLength - src>>timeShift&timeShiftMask)
	}
	d := r.R32(regTimeDivider)
	return (d&timeWholeMask+1)*1e6 + 1e6/(d>>timeFracShift&timeFracMask+1)
}

const forgetWait = 4 * time.Millisecond

// forget has the engines at work forget every address they
// remember: a page is about to be someone else's, and a program may use an
// address it no longer has (CVE-2022-0330). Every piece of work starts by
// forgetting them, so an engine at rest need not be told.
func (*gen9) forget(g *GPU) {
	for _, e := range g.engines {
		if !e.working() {
			continue
		}
		g.regs.W32(e.class.forget, 1)
		if !g.wait(e.class.forget, 1, 0, forgetWait) {
			g.log.Warnf("%s engine: still remembers addresses after %v", e.class.name, forgetWait)
		}
	}
}
