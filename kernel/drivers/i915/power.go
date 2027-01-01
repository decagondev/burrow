package i915

// power.go - the chip's clock and its rest (W61-S07). While an engine works
// the clock follows how much of the time it does, as Linux's intel_rps.c
// does for these chips: up when it is kept busy, down when it often waits,
// by steps that double. A tenth of a second after the last work the clock
// is at its lowest and the chip may sleep ("RC6"), which its power
// management does by itself once no part is asked to stay awake; the next
// work wakes it. Nothing may touch an engine's registers while it sleeps:
// rouse first. Values are those of Linux's intel_rc6.c and intel_rps.c (MIT
// licence).

import (
	"fmt"
	"sync"
	"time"
)

const (
	lookEvery    = 10 * time.Millisecond
	quietLooks   = 10 // looks without work before it may sleep
	busyEnough   = 85 // per cent of the time at work: faster
	idleEnough   = 60 // slower
	clockPerMHz  = 3  // a clock's unit is 50/3 MHz
	clockUnitMHz = 50
	idleCount    = 10 // in ringMaxIdle
)

// clock is the chip's.
type clock struct {
	g *GPU

	mu                    sync.Mutex
	lowest, good, highest int // in the chip's unit
	now, step             int
	working               int           // engines
	since                 time.Time     // ...from when
	busy                  time.Duration // at work since the last look
	looked                time.Time
	quiet                 int // looks without work
	ticking               bool
	awake                 bool
	rests                 bool // it may sleep: the firmware gave it somewhere to keep its state
}

func megahertz(n int) int { return (n*clockUnitMHz + clockPerMHz/2) / clockPerMHz }

// newClock reads what speeds there are and sets how the chip rests. It is
// awake.
func (g *GPU) newClock() *clock {
	c := &clock{g: g, awake: true}
	r := g.regs
	caps := r.R32(regClockCaps)
	c.highest, c.good, c.lowest = int(caps&0xFF)*clockPerMHz, int(caps>>8&0xFF)*clockPerMHz, int(caps>>16&0xFF)*clockPerMHz
	c.good = max(min(c.good, c.highest), c.lowest)
	if c.highest == 0 { // a chip that does not say runs as the firmware left it
		return c
	}
	r.W32(regClockMask, ^uint32(0)) // no interrupts: this driver looks itself
	r.W32(regClockVideo, uint32(c.good)<<clockShift)
	r.W32(regClockIdle, 10)
	for _, s := range []setting{{regClockUpEI, 12500}, {regClockUpAt, 11875}, {regClockDownEI, 25000}, {regClockDownAt, 21250}} {
		r.W32(s.reg, s.v)
	}
	r.W32(regClockControl, clockOn)
	c.set(c.lowest)
	c.rests = r.R32(regRestPlace) != 0
	if c.rests {
		c.allowRest()
	}
	return c
}

// allowRest lets the chip sleep whenever it is not asked to be awake.
func (c *clock) allowRest() {
	r, rate := c.g.regs, uint32(54<<16)
	if c.g.Model.Family == skylake {
		rate *= 2 // WaRsDoubleRc6WrlWithCoarsePowerGating
	}
	for _, s := range []setting{{0xA09C, rate}, {0xA0A8, 125000}, {0xA0AC, 25},
		{0xC3E4, 10}, {0xA0B0, 0}, {0xA0C4, 250}, {0xA0C8, 250}, {0xA0B8, 37500},
		{regRC6Control, 1<<31 | 1<<18 | 1<<27}, {regPowerGate, 3}} {
		r.W32(s.reg, s.v)
	}
}

// set asks for a speed.
func (c *clock) set(n int) {
	n = max(min(n, c.highest), c.lowest)
	if n == c.now {
		return
	}
	c.now = n
	limits := uint32(c.highest) << clockShift
	if n == c.lowest {
		limits |= uint32(c.lowest) << clockLowShift
	}
	c.g.regs.W32(regClockLimits, limits)
	c.g.regs.W32(regClockAsk, uint32(n)<<clockShift)
}

// rouse has the chip awake, for a tenth of a second at least.
func (c *clock) rouse() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rouseLocked()
}

func (c *clock) rouseLocked() {
	c.quiet = 0
	if !c.awake {
		c.awake = true
		if err := c.g.stir(); err != nil {
			c.g.log.Errorf("%v", err)
		}
	}
	if !c.ticking {
		c.ticking, c.looked, c.busy, c.step = true, time.Now(), 0, 0
		time.AfterFunc(lookEvery, c.look)
	}
}

// begin is an engine's word that it is given work; end, that it has none.
func (c *clock) begin() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rouseLocked()
	if c.working++; c.working == 1 {
		c.since = time.Now()
		if c.now < c.good {
			c.set(c.good)
		}
	}
}

func (c *clock) end() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.working--; c.working == 0 {
		c.busy += time.Since(c.since)
	}
}

// look sets the speed by how busy the chip was since the last one.
func (c *clock) look() {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if c.working > 0 {
		c.busy += now.Sub(c.since)
		c.since = now
	}
	part := int(100 * c.busy / max(now.Sub(c.looked), 1))
	c.busy, c.looked = 0, now
	switch {
	case part >= busyEnough:
		c.step = max(2*c.step, 1)
	case part < idleEnough:
		c.step = min(2*c.step, -1)
	default:
		c.step = 0
	}
	if c.step = max(min(c.step, c.highest), -c.highest); c.step != 0 {
		c.set(c.now + c.step)
	}
	if c.quiet++; c.working > 0 || part > 0 {
		c.quiet = 0
	}
	if c.quiet < quietLooks {
		time.AfterFunc(lookEvery, c.look)
		return
	}
	c.ticking = false
	c.set(c.lowest)
	if c.rests {
		c.awake = false
		c.g.letSleep()
	}
}

// actual is the speed the chip runs at, and the one asked for.
func (c *clock) actual() (is, asked int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rouseLocked()
	return int(c.g.regs.R32(regClockNow) >> clockShift), c.now
}

func (c *clock) String() string {
	if c.highest == 0 {
		return "one clock"
	}
	s := fmt.Sprintf("%d to %d MHz", megahertz(c.lowest), megahertz(c.highest))
	if c.rests {
		s += ", sleeps"
	}
	return s
}

// stir wakes a chip that slept; letSleep is its opposite.
func (g *GPU) stir() error {
	for _, w := range wells {
		g.regs.W32(w.ask, maskOn(wakeKernel))
	}
	for _, w := range wells {
		if !g.wait(w.awake, wakeKernel, wakeKernel, wakeWait) {
			return fmt.Errorf("i915: the part behind register %#x does not wake", w.ask)
		}
	}
	return nil
}

func (g *GPU) letSleep() {
	for _, w := range wells {
		g.regs.W32(w.ask, maskOff(wakeKernel))
	}
}
