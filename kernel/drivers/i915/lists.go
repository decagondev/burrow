package i915

// lists.go - how a Gen9 engine is given work (execution lists): each context
// has a ring of its own in the global addresses, its state is an image the
// engine loads and saves by itself, and the engine is told which to carry
// out next. It reports in its status page when it is done with one.

import (
	"errors"
	"fmt"
	"time"
)

type lists struct {
	e        *Engine
	fixes    *buffer // contextFixes, or nil
	fixBytes int
	golden   []byte // the state a new context starts from
	event    int    // the last event read
}

func newLists(e *Engine) (*lists, error) {
	l := &lists{e: e}
	if !e.class.render {
		return l, nil
	}
	var err error
	if l.fixes, err = e.g.table.make(1); err != nil {
		return nil, err
	}
	cmds := contextFixes(l.fixes.at + pageBytes/2)
	for i, v := range cmds {
		l.fixes.put(i*4, v)
	}
	l.fixBytes = len(cmds) * 4
	return l, nil
}

func (l *lists) start() {
	e := l.e
	e.w(ringResetCtl, maskOff(resetRequest))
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
	l.event = last
	e.status.put(statusWriteAt, last)
	e.w(ringStatusPtr, 0xFFFF<<16|last<<8|last)
	e.r(ringStatusPtr)
}

func (l *lists) stop() {
	e := l.e
	e.w(ringMode, maskOn(modeStop))
	e.g.wait(e.class.base+ringMode, modeIdle, modeIdle, stopWait) // it may be past listening
	if !l.ready() {
		e.g.log.Warnf("%s engine: not ready for a reset; resetting it all the same", e.class.name)
	}
}

// ready asks the engine to come to a rest.
func (l *lists) ready() bool {
	e := l.e
	ctl := e.class.base + ringResetCtl
	now := e.g.regs.R32(ctl)
	if now&resetCatError != 0 {
		e.g.regs.W32(ctl, maskOn(resetCatError))
		return e.g.wait(ctl, resetCatError, 0, readyWait)
	}
	if now&resetReady != 0 {
		return true
	}
	e.g.regs.W32(ctl, maskOn(resetRequest))
	return e.g.wait(ctl, resetReady, resetReady, readyWait)
}

func (l *lists) imagePages() int {
	if l.e.class.render {
		return 22
	}
	return 2
}

func (l *lists) newContext(c *Context) (err error) {
	g := l.e.g
	if c.image, err = g.table.make(l.imagePages()); err != nil {
		return err
	}
	if c.ring, err = g.table.make(ringPages); err != nil {
		g.table.drop(c.image)
		return err
	}
	l.fillImage(c.image, c.space.(*deepSpace), c.ring.at, l.golden)
	return nil
}

func (l *lists) dropContext(c *Context) {
	l.e.g.table.drop(c.image)
	l.e.g.table.drop(c.ring)
}

// release: the engine saved the context when it was done.
func (*lists) release(*Context) {}

func (*lists) batch(va uint64, _ bool) []uint32 { return batch(va) }

func (*lists) most() int { return 1 << 30 } // they are in the context's ring already

// commands are body between a flush and the work's number.
func (l *lists) commands(body []uint32, seq uint32) []uint32 {
	c := l.e.class
	return append(append(c.before(), body...), c.after(l.e.status.at+statusSeqAt, seq)...)
}

func (l *lists) fits(c *Context, body []uint32) bool { return c.fits(len(l.commands(body, 0)) * 4) }

func (l *lists) add(w *work, body []uint32) {
	w.c.write(l.commands(body, w.seq))
	w.end = w.c.tail
}

func (l *lists) give(c *Context, ws []*work) {
	c.image.put(statePage*pageBytes+wordRingTail*4, uint32(ws[len(ws)-1].end))
	d := descriptor(c.image.at, c.id)
	for _, v := range [...]uint32{0, 0, uint32(d >> 32), uint32(d)} { // the second place stays empty
		l.e.w(ringSubmit, v)
	}
}

// out reads what the engine reported of contexts; true when ours is out.
func (l *lists) out() (out bool) {
	st := l.e.status
	last := int(st.get(statusWriteAt)) % 8
	for l.event != last && last < statusEntries {
		l.event = (l.event + 1) % statusEntries
		ev := st.get(statusEventsAt + l.event*8)
		if ev&eventIdleActive == 0 && ev&(eventComplete|eventSwitch|eventActiveIdle|eventPreempted) != 0 {
			out = true
		}
	}
	return out
}

const goldenWait = time.Second

// first runs a context that sets what every context must have set, and
// keeps its state for the others to start from.
func (l *lists) first() error {
	e := l.e
	s, err := e.g.NewSpace()
	if err != nil {
		return err
	}
	defer s.Close()
	c, err := e.NewContext(s)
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
	if err := c.settled(); err != nil {
		return err
	}
	if c.Broken() || !f.IsDone() {
		return errors.New("i915: the " + e.class.name + " engine does not finish its first work")
	}
	l.golden = c.image.copyOut()
	c.Close()
	return nil
}

// settled waits without interrupts, which nobody hears yet.
func (c *Context) settled() error {
	e := c.e
	for end := time.Now().Add(goldenWait); !c.idle(); {
		if time.Now().After(end) {
			e.watch.Stop()
			return fmt.Errorf("i915: the %s engine does not run: %s", e.class.name, e.State())
		}
		pause(pollEvery)
		e.look(true)
	}
	return nil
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
