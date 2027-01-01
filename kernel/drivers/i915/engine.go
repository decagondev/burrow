package i915

// engine.go - an engine and the contexts waiting for it. The engine is given
// one context at a time with all the work it has, which it does in order;
// when it reports the context finished it gets the next. Work is numbered
// in the order it is given, and each piece ends by writing its number.

import (
	"fmt"
	"sync"
	"syscall"
	"time"

	"burrow/kernel/drm"
)

// class is a kind of engine.
type class struct {
	name       string
	base       uint32
	render     bool
	imagePages int
	resetBit   uint32
	irqShift   int
	mocs       uint32
	faultID    uint32 // in the register that reports faults
	forget     uint32 // the register that has it forget addresses
}

var classes = [...]class{
	{"render", baseRender, true, 22, resetRender, irqRenderShift, regMocsRender, 0, regForgetRender},
	{"copy", baseBlitter, false, 2, resetBlitter, irqBlitShift, regMocsBlitter, 2, regForgetBlitter},
}

// Engine is one of the chip's.
type Engine struct {
	g        *GPU
	class    *class
	status   *buffer // the engine's own status page
	fixes    *buffer // contextFixes, or nil
	fixBytes int
	golden   []byte // the state a new context starts from

	mu      sync.Mutex
	room    *sync.Cond // a piece of work is over
	queue   []*work    // waiting, in order
	running []*work    // of one context, in the chip
	busy    bool       // the chip has a context of ours,
	now     *Context   // this one
	event   int        // the last event read
	seq     uint32     // the last number given
	turn    uint64     // counts what the engine was given or finished
	watch   *time.Timer
}

// work is one piece of it.
type work struct {
	c     *Context
	seq   uint32
	end   int // the ring's tail after it
	fence *drm.Fence
}

func (e *Engine) Name() string        { return e.class.name }
func (e *Engine) r(off uint32) uint32 { return e.g.regs.R32(e.class.base + off) }
func (e *Engine) w(off, v uint32)     { e.g.regs.W32(e.class.base+off, v) }

func newEngine(g *GPU, c *class) (*Engine, error) {
	e := &Engine{g: g, class: c}
	e.room = sync.NewCond(&e.mu)
	var err error
	if e.status, err = g.table.make(1); err != nil {
		return nil, err
	}
	if c.render {
		if e.fixes, err = g.table.make(1); err != nil {
			return nil, err
		}
		cmds := contextFixes(e.fixes.at + pageBytes/2)
		for i, v := range cmds {
			e.fixes.put(i*4, v)
		}
		e.fixBytes = len(cmds) * 4
	}
	e.start()
	return e, e.makeGolden()
}

// start readies the engine, at first and after a reset. e.mu is held or
// nobody knows the engine yet.
func (e *Engine) start() {
	if e.class.render {
		e.g.change(renderChanges)
		for _, s := range renderSettings {
			e.g.regs.W32(s.reg, s.v)
		}
		list := allowed(e.g.Model.Family)
		for i := range uint32(ringAllowed) {
			v := e.class.base + 0x94 // a register that does nothing
			if int(i) < len(list) {
				v = list[i]
			}
			e.w(ringAllow+i*4, v)
		}
	}
	e.class.setCaching(e.g.regs)
	e.w(ringStatusMask, ^uint32(0))
	e.w(ringMaxIdle, idleCount) // a reset forgets it
	e.w(ringGfxMode, maskOn(gfxRunLists))
	e.w(ringMode, maskOff(modeStop))
	e.w(ringStatusPage, e.status.at)
	e.r(ringStatusPage)
	e.w(ringErrorMask, ^uint32(0))
	e.w(ringErrors, ^uint32(0))
	e.w(ringErrorMask, ^uint32(errInstruction))
	e.w(ringIRQMask, ^uint32((irqUser|irqError|irqSwitch)<<e.class.irqShift))
	const last = statusEntries - 1
	e.event = last
	e.status.put(statusWriteAt, last)
	e.w(ringStatusPtr, 0xFFFF<<16|last<<8|last)
	e.r(ringStatusPtr)
}

// next gives the engine the first context waiting, with all its work that
// stands at the front. e.mu is held.
func (e *Engine) next() {
	if e.busy || len(e.queue) == 0 || e.g.dead.Load() {
		return
	}
	c, n := e.queue[0].c, 1
	for n < len(e.queue) && e.queue[n].c == c {
		n++
	}
	e.running = append(e.running[:0], e.queue[:n]...)
	e.queue = append(e.queue[:0], e.queue[n:]...)
	c.image.put(statePage*pageBytes+wordRingTail*4, uint32(e.running[n-1].end))
	e.now = c
	e.setBusy(true)
	d := descriptor(c.image.at, c.id)
	for _, v := range [...]uint32{0, 0, uint32(d >> 32), uint32(d)} { // the second place stays empty
		e.w(ringSubmit, v)
	}
	e.arm()
}

// setBusy notes whether the chip has a context, and tells the clock. e.mu
// is held.
func (e *Engine) setBusy(is bool) {
	if is == e.busy {
		return
	}
	if e.busy = is; is {
		e.g.clock.begin()
	} else {
		e.g.clock.end()
	}
}

// arm starts the watch over the piece of work the engine is at.
func (e *Engine) arm() {
	e.turn++
	turn := e.turn
	if e.watch != nil {
		e.watch.Stop()
	}
	e.watch = time.AfterFunc(e.g.hangAfter, func() { e.late(turn) })
}

// done is the number the engine wrote last.
func (e *Engine) done() uint32 { return e.status.get(statusSeqAt) }

// look takes what the engine finished and gives it more.
func (e *Engine) look(irq bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := e.finished()
	if n > 0 {
		if !irq {
			e.g.missed.Add(uint64(n))
		}
		if len(e.running) > 0 {
			e.arm()
		}
	}
	if e.events() {
		e.stopped()
	}
	e.next()
}

// finished signals the work whose number has come, and says how many.
func (e *Engine) finished() int {
	done, n := e.done(), 0
	for n < len(e.running) && int32(done-e.running[n].seq) >= 0 {
		w := e.running[n]
		w.c.head = w.end
		w.fence.Signal(nil)
		n++
	}
	if n > 0 {
		e.running = append(e.running[:0], e.running[n:]...)
		e.room.Broadcast()
	}
	return n
}

// events reads what the engine reported of contexts; true when ours is out.
func (e *Engine) events() (out bool) {
	last := int(e.status.get(statusWriteAt)) % 8
	for e.event != last && last < statusEntries {
		e.event = (e.event + 1) % statusEntries
		ev := e.status.get(statusEventsAt + e.event*8)
		if ev&eventIdleActive == 0 && ev&(eventComplete|eventSwitch|eventActiveIdle|eventPreempted) != 0 {
			out = true
		}
	}
	return out
}

// stopped is the engine without a context. Work of it that is not done will
// never be: the context broke.
func (e *Engine) stopped() {
	e.setBusy(false)
	e.room.Broadcast() // Close waits for this
	if e.watch != nil {
		e.watch.Stop()
	}
	if len(e.running) == 0 || e.finished() > 0 && len(e.running) == 0 {
		return
	}
	e.g.log.Warnf("%s engine: context %d left with work undone", e.class.name, e.running[0].c.id)
	e.condemn(e.running[0].c)
}

// condemn ends a context: what it has here and what it will ever ask for
// fails. e.mu is held.
func (e *Engine) condemn(c *Context) {
	c.broken = true
	for _, w := range e.running {
		w.fence.Signal(syscall.EIO)
	}
	e.running = e.running[:0]
	keep := e.queue[:0]
	for _, w := range e.queue {
		if w.c == c {
			w.fence.Signal(syscall.EIO)
			continue
		}
		keep = append(keep, w)
	}
	e.queue = keep
	e.room.Broadcast()
}

// State is where the engine is, for a log.
func (e *Engine) State() string {
	return fmt.Sprintf("at %#x (ring %#x of %#x), command %#x, errors %#x",
		uint64(e.r(ringActiveHigh))<<32|uint64(e.r(ringActive)), e.r(ringHead)&headMask, e.r(ringTail), e.r(ringInstr), e.r(ringErrors))
}
