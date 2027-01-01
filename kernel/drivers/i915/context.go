package i915

// context.go - a program's place on an engine: its addresses, its state,
// and the ring its work is written into.

import (
	"errors"
	"fmt"
	"syscall"
	"time"

	"burrow/kernel/drm"
)

const fenceDriver = "i915" // on its fences

// Context is one program's on one engine.
type Context struct {
	e     *Engine
	id    uint32
	space *Space
	image *buffer
	ring  *buffer
	line  uint64 // its fences' number

	// Under e.mu:
	tail, head int // in the ring: where the next work goes, what is done
	broken     bool
}

// NewSpace is a set of addresses for contexts.
func (g *GPU) NewSpace() (*Space, error) { return newSpace(g.pages, g.none) }

// NewContext makes a context with the addresses of s.
func (e *Engine) NewContext(s *Space) (*Context, error) { return e.newContext(s, e.golden) }

func (e *Engine) newContext(s *Space, golden []byte) (*Context, error) {
	c := &Context{e: e, id: e.g.ids.Add(1) % descIDs, space: s, line: drm.NewContext()}
	var err error
	if c.image, err = e.g.table.make(e.class.imagePages); err != nil {
		return nil, err
	}
	if c.ring, err = e.g.table.make(ringPages); err != nil {
		e.g.table.drop(c.image)
		return nil, err
	}
	e.fillImage(c.image, s, c.ring.at, golden)
	return c, nil
}

// Run has the engine carry out the commands at va, after what the context
// asked for before.
func (c *Context) Run(va uint64) (*drm.Fence, error) { return c.add(batch(va)) }

// add puts body into the ring, between a flush and the work's number.
func (c *Context) add(body []uint32) (*drm.Fence, error) {
	e := c.e
	e.mu.Lock()
	defer e.mu.Unlock()
	commands := func(seq uint32) []uint32 {
		return append(append(e.class.before(), body...), e.class.after(e.status.at+statusSeqAt, seq)...)
	}
	for n := len(commands(0)) * 4; !c.fits(n) && !c.broken && !e.g.dead.Load(); {
		e.room.Wait()
	}
	if c.broken || e.g.dead.Load() {
		return nil, syscall.EIO
	}
	e.seq++
	c.write(commands(e.seq))
	w := &work{c: c, seq: e.seq, end: c.tail, fence: drm.NewFence(fenceDriver, e.class.name, c.line, uint64(e.seq))}
	e.queue = append(e.queue, w)
	e.next()
	return w.fence, nil
}

// spare keeps the tail from ever meeting the head, which would mean empty.
const spare = lineBytes

// fits says whether n bytes do, with the ring's end filled up if need be.
func (c *Context) fits(n int) bool {
	free := c.head - c.tail
	if free <= 0 {
		free += ringBytes
	}
	if c.tail+n > ringBytes {
		n += ringBytes - c.tail
	}
	return n+spare <= free
}

// write puts words at the tail; work never crosses the ring's end.
func (c *Context) write(words []uint32) {
	if c.tail+len(words)*4 > ringBytes {
		for ; c.tail < ringBytes; c.tail += 4 {
			c.ring.put(c.tail, miNoop)
		}
		c.tail = 0
	}
	for _, v := range words {
		c.ring.put(c.tail, v)
		c.tail += 4
	}
	c.tail %= ringBytes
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
	c.broken = true
	e.mu.Unlock()
	e.g.table.drop(c.image)
	e.g.table.drop(c.ring)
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

const goldenWait = time.Second

// makeGolden runs the engine's first context, which sets what every context
// must have set, and keeps its state for the others to start from.
func (e *Engine) makeGolden() error {
	s, err := e.g.NewSpace()
	if err != nil {
		return err
	}
	defer s.Close()
	c, err := e.newContext(s, nil)
	if err != nil {
		return err
	}
	var body []uint32
	if e.class.render {
		body = loadRegs(contextSettings(e.g.Model.Family))
	}
	f, err := c.add(body)
	if err != nil {
		return err
	}
	// nobody hears the chip's interrupts yet
	for end := time.Now().Add(goldenWait); !c.idle(); {
		if time.Now().After(end) {
			e.watch.Stop()
			return fmt.Errorf("i915: the %s engine does not run: %s", e.class.name, e.State())
		}
		pause(pollEvery)
		e.look(true)
	}
	if c.Broken() || !f.IsDone() {
		return errors.New("i915: the " + e.class.name + " engine does not finish its first work")
	}
	e.golden = c.image.copyOut()
	c.Close()
	return nil
}

func (c *Context) idle() bool { c.e.mu.Lock(); defer c.e.mu.Unlock(); return !c.inUse() }
