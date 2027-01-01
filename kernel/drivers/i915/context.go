package i915

// context.go - a program's place on an engine: its addresses, its state,
// and the ring its work is written into.

import (
	"syscall"

	"burrow/kernel/drm"
)

const fenceDriver = "i915" // on its fences

// Context is one program's on one engine.
type Context struct {
	e     *Engine
	id    uint32
	space Space
	image *buffer // its state, where the engine has any
	ring  *buffer // its own, on Gen9 (lists.go)
	line  uint64  // its fences' number

	// Under e.mu:
	tail, head int // in the ring: where the next work goes, what is done
	broken     bool
	fresh      bool // on Haswell: has no state to load yet
}

// NewSpace is a set of addresses for contexts.
func (g *GPU) NewSpace() (Space, error) { return g.gen.newSpace(g) }

// NewContext makes a context with the addresses of s.
func (e *Engine) NewContext(s Space) (*Context, error) {
	c := &Context{e: e, id: e.g.ids.Add(1) % descIDs, space: s, line: drm.NewContext()}
	if err := e.way.newContext(c); err != nil {
		return nil, err
	}
	return c, nil
}

// Run has the engine carry out the commands at va, after what the context
// asked for before.
func (c *Context) Run(va uint64) (*drm.Fence, error) { return c.add(c.e.way.batch(va, false)) }

// add puts body into the ring, between a flush and the work's number.
func (c *Context) add(body []uint32) (*drm.Fence, error) {
	e := c.e
	e.mu.Lock()
	defer e.mu.Unlock()
	for !e.way.fits(c, body) && !c.broken && !e.g.dead.Load() {
		e.room.Wait()
	}
	if c.broken || e.g.dead.Load() {
		return nil, syscall.EIO
	}
	e.seq++
	w := &work{c: c, seq: e.seq, fence: drm.NewFence(fenceDriver, e.class.name, c.line, uint64(e.seq))}
	e.way.add(w, body)
	e.queue = append(e.queue, w)
	e.next()
	return w.fence, nil
}

// Broken says whether the context was ended for what it did.
func (c *Context) Broken() bool { c.e.mu.Lock(); defer c.e.mu.Unlock(); return c.broken }

// Close gives the context's memory back once the engine is done with it.
func (c *Context) Close() {
	e := c.e
	e.mu.Lock()
	for c.inUse() && !e.g.dead.Load() {
		e.room.Wait()
	}
	e.way.release(c)
	c.broken = true
	e.mu.Unlock()
	e.way.dropContext(c)
}

// inUse says whether the engine has, or will get, this context.
func (c *Context) inUse() bool {
	e := c.e
	if e.busy && e.now == c {
		return true
	}
	for _, w := range e.queue {
		if w.c == c {
			return true
		}
	}
	return false
}

func (c *Context) idle() bool { c.e.mu.Lock(); defer c.e.mu.Unlock(); return !c.inUse() }
