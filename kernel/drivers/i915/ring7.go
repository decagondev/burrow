package i915

// ring7.go - how a Haswell engine is given work (ring submission): it has
// one ring for everybody's, and no idea whose turn it is. This driver gives
// it one context's work at a time, from a standstill; when that is another
// context's than before, the render engine is first told to save the state
// it has and to load the other's. An image must outlive its turn: what the
// engine has is saved when it is told to take the next. Order and values
// are those of Linux's intel_ring_submission.c (MIT licence).

import (
	"errors"
	"time"

	"burrow/kernel/drm"
)

const (
	ringPages7  = 8
	ringBytes7  = ringPages7 * pageBytes
	imagePages7 = 17
	mostGiven   = 32 // pieces of work; with room to spare in the ring
	ringWait    = 5 * time.Millisecond
	syncWait    = 2 * time.Millisecond
)

type ring7 struct {
	e       *Engine
	dir     uint32 // the page tables
	ring    *buffer
	scratch *buffer // what nobody reads
	null    *buffer // first work's commands (gen7null.go)
	tail    int

	// The render engine's, under e.mu:
	loaded *Context // whose state it has; nil: nobody's
	park   *Context // has nothing worth keeping
	golden []byte   // the state a new context starts from
}

func newRing7(e *Engine, dir uint32) (*ring7, error) {
	r := &ring7{e: e, dir: dir}
	var err error
	if r.ring, err = e.g.table.make(ringPages7); err != nil {
		return nil, err
	}
	if r.scratch, err = e.g.table.make(1); err != nil || !e.class.render {
		return r, err
	}
	if r.null, err = e.g.table.make(1); err != nil {
		return nil, err
	}
	nullState(r.null)
	return r, nil
}

func (r *ring7) start() {
	e := r.e
	r.tail, r.loaded = 0, nil
	if !r.empty() {
		e.g.log.Warnf("%s engine: its ring does not go back to the start", e.class.name)
	}
	status, notHere := uint32(regStatusBlit), ^uint32(0)
	if e.class.render {
		status, notHere = regStatusRender, ^uint32(irqUser)
	}
	e.g.regs.W32(status, e.status.at)
	e.g.regs.R32(status)
	e.w(ringStatusMask, notHere)
	e.w(ringSync, maskOn(syncForgets|syncFlush))
	if !e.g.wait(e.class.base+ringSync, syncFlush, 0, syncWait) {
		e.g.log.Warnf("%s engine: does not say that it forgot its addresses", e.class.name)
	}
	if e.class.render {
		for _, s := range settings7 {
			e.g.regs.W32(s.reg, s.v)
		}
	}
	e.w(ringMaxIdle, idleCount) // a reset forgets it
	e.w(ringIRQMask, ^uint32(irqUser<<e.class.irqShift))
	e.r(ringHead)
	e.w(ringStart, r.ring.at)
	e.w(ringDirValid, dirAll)
	e.w(ringDirBase, r.dir)
	e.w(ringGfxMode, maskOn(gfxOwnAddresses))
	e.w(ringHead, 0)
	e.w(ringTail, 0)
	e.r(ringTail)
	e.w(ringCtl, ringBytes7-pageBytes|ringValid)
	if !e.g.wait(e.class.base+ringCtl, ringValid, ringValid, ringWait) {
		e.g.log.Warnf("%s engine: its ring does not start", e.class.name)
	}
	e.w(ringMode, maskOff(modeStop))
}

// empty takes the ring from the engine; true if it is at its start.
func (r *ring7) empty() bool {
	e := r.e
	e.w(ringHead, e.r(ringTail))
	e.r(ringHead)
	e.w(ringCtl, 0)
	e.r(ringCtl)
	e.w(ringHead, 0)
	e.w(ringTail, 0)
	return e.r(ringHead)&headMask == 0
}

func (r *ring7) stop() {
	e := r.e
	e.w(ringMode, maskOn(modeStop))
	e.g.wait(e.class.base+ringMode, modeIdle, modeIdle, stopWait) // it may be past listening
	if !r.empty() && !r.empty() {
		e.g.log.Warnf("%s engine: does not let go of its ring; resetting it all the same", e.class.name)
	}
}

// newContext: only the render engine has state to keep.
func (r *ring7) newContext(c *Context) (err error) {
	if !r.e.class.render {
		return nil
	}
	if c.image, err = r.e.g.table.make(imagePages7); err != nil {
		return err
	}
	if c.fresh = r.golden == nil; !c.fresh {
		c.image.copyIn(r.golden)
	}
	return nil
}

func (r *ring7) dropContext(c *Context) {
	if c.image != nil {
		r.e.g.table.drop(c.image)
	}
}

// release has the engine take another context's state if it has c's.
func (r *ring7) release(c *Context) {
	if r.loaded != c || c.image == nil || r.e.g.dead.Load() {
		return
	}
	away := r.away()
	for !drm.Over([]*drm.Fence{away}) && !r.e.g.dead.Load() {
		r.e.room.Wait()
	}
}

// away is a piece of work that does nothing, of the context without state.
func (r *ring7) away() *drm.Fence {
	e := r.e
	e.seq++
	w := &work{c: r.park, seq: e.seq, fence: drm.NewFence(fenceDriver, e.class.name, r.park.line, uint64(e.seq))}
	e.queue = append(e.queue, w)
	e.next()
	return w.fence
}

func (*ring7) most() int { return mostGiven }

// fits: the ring is empty whenever work is given.
func (*ring7) fits(*Context, []uint32) bool { return true }

func (*ring7) add(w *work, body []uint32) { w.words = body }

// give writes it all, then tells the engine.
func (r *ring7) give(c *Context, ws []*work) {
	for i, w := range ws {
		r.put(r.before())
		if i == 0 && r.loaded != c && c.image != nil {
			for _, words := range r.swap(c) {
				r.put(words)
			}
			r.loaded, c.fresh = c, c == r.park
		}
		r.put(w.words)
		r.put(r.after(w.seq))
		w.words = nil
	}
	const pair = 8 // the tail is always at one
	if r.tail%pair != 0 {
		r.put([]uint32{miNoop})
	}
	r.e.w(ringTail, uint32(r.tail))
}

// put writes words, which never cross the ring's end.
func (r *ring7) put(words []uint32) {
	if r.tail+len(words)*4 > ringBytes7 {
		for ; r.tail < ringBytes7; r.tail += 4 {
			r.ring.put(r.tail, miNoop)
		}
		r.tail = 0
	}
	for _, v := range words {
		r.ring.put(r.tail, v)
		r.tail += 4
	}
	r.tail %= ringBytes7
}

// out: the last number is the last the engine does.
func (r *ring7) out() bool { return len(r.e.running) == 0 }

// first runs the chip's pipeline once through with nothing in it, and
// keeps the state it then has for contexts to start from.
func (r *ring7) first() error {
	e := r.e
	s, err := e.g.NewSpace()
	if err != nil {
		return err
	}
	c, err := e.NewContext(s)
	if err != nil {
		return err
	}
	if !e.class.render {
		err = r.try(c, nil)
		c.Close()
		return err
	}
	if r.park, err = e.NewContext(s); err != nil {
		return err
	}
	body := append(loadReg(e.class.base+ringSync, maskOn(syncOrder)), miNoop)
	if err := r.try(c, append(body, r.batch(uint64(r.null.at), true)...)); err != nil {
		return err
	}
	e.mu.Lock()
	r.away() // which saves c's state
	e.mu.Unlock()
	if err := r.park.settled(); err != nil {
		return err
	}
	r.golden = c.image.copyOut()
	c.Close()
	return nil
}

func (r *ring7) try(c *Context, body []uint32) error {
	f, err := c.add(body)
	if err != nil {
		return err
	}
	if err := c.settled(); err != nil {
		return err
	}
	if c.Broken() || !f.IsDone() {
		return errors.New("i915: the " + r.e.class.name + " engine does not finish its first work")
	}
	return nil
}
