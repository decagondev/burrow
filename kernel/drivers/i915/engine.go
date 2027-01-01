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
	name     string
	base     uint32
	render   bool
	resetBit uint32
	irqShift int
	mocs     uint32
	forget   uint32 // the register that has it forget addresses
}

// Engine is one of the chip's.
type Engine struct {
	g      *GPU
	class  *class
	way    way
	status *buffer // the engine's own status page

	mu      sync.Mutex
	room    *sync.Cond // a piece of work is over
	queue   []*work    // waiting, in order
	running []*work    // of one context, in the chip
	busy    bool       // the chip has a context of ours,
	now     *Context   // this one
	seq     uint32     // the last number given
	turn    uint64     // counts what the engine was given or finished
	watch   *time.Timer
}

// work is one piece of it.
type work struct {
	c     *Context
	seq   uint32
	end   int      // the ring's tail after it
	words []uint32 // it, until it is in a ring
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
	if e.way, err = g.gen.way(e); err != nil {
		return nil, err
	}
	e.way.start()
	return e, e.way.first()
}

// next gives the engine the first context waiting, with all its work that
// stands at the front. e.mu is held.
func (e *Engine) next() {
	if e.busy || len(e.queue) == 0 || e.g.dead.Load() {
		return
	}
	c, n := e.queue[0].c, 1
	for n < len(e.queue) && n < e.way.most() && e.queue[n].c == c {
		n++
	}
	e.running = append(e.running[:0], e.queue[:n]...)
	e.queue = append(e.queue[:0], e.queue[n:]...)
	e.now = c
	e.setBusy(true)
	e.way.give(c, e.running)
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
	if e.busy && e.way.out() {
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
