package i915

// gen.go - what the generations of the chip do each in their own way. The
// queues, the watch over work that does not end, resets and programs'
// requests are the same for all; gen9.go and gen7.go have the rest.

import "burrow/kernel/drivers/i915/display"

// gen is one generation, for one chip.
type gen interface {
	name() string
	registers(r Regs) Regs // how they may be written
	wells() []well
	// awake is called when every well says it is, and waits for the rest.
	awake(g *GPU)
	shape(r Regs, m Model) Shape
	ticks(r Regs) uint32 // a second of the engines' clock
	entries() tableForm
	tableEntries(ctl uint32) int // the global table's size, by the PC's graphics control
	speeds() speeds
	classes() []class
	way(e *Engine) (way, error) // how e is given work

	// setup is what a full reset undoes, but for the engines.
	setup(g *GPU)
	maskAll(g *GPU)
	listen(g *GPU)
	interrupt(g *GPU) bool
	fault(g *GPU, c *class) (fault, bool)
	// forget has no engine remember where memory was.
	forget(g *GPU)

	// spaces readies the sets of addresses, newSpace makes one.
	spaces(g *GPU) error
	newSpace(g *GPU) (Space, error)
	spaceBits() int
	// shared: every program has the same addresses, the driver places the
	// buffers in them, and work names them by relocations.
	shared() bool

	// answer is what this generation says to a question of GETPARAM.
	answer(q int32) (int32, bool)

	// screen is which screen it has, shownEntry the global table's entry for
	// a page of a picture: the screen reads memory, not the caches.
	screen() display.Generation
	shownEntry(pa uint64) uint64

	// For gputest: where its pages are, a command that writes v to va, one
	// that goes on at va, and whether nonsense is told at once.
	testPlaces(n uint32) testPlaces
	store(va uint64, v uint32) []uint32
	jump(va uint64) []uint32
	tellsErrors() bool
}

// well is a part of the chip that sleeps by itself: the register that asks
// it to stay awake, and the one that says it is.
type well struct{ ask, awake uint32 }

// tableForm is how the global address table is laid out.
type tableForm struct {
	base, bar uint32 // where in BAR 0, and how big that is
	entry     uint32 // bytes
	encode    func(pa uint64) uint64
}

// speeds is how the chip's clock counts and is asked (power.go).
type speeds struct {
	mhz, parts   int  // a unit is mhz/parts MHz
	steps        int  // units in what the chip names its limits in
	askAt, lowAt uint // where the speed asked for stands, and the lowest
	nowAt        uint // and the one it runs at
	nowMask      uint32
	place        bool // it sleeps only where the firmware gave it a place for its state
	rest         func(*GPU) []setting
}

// Space is a set of addresses for contexts.
type Space interface {
	// Map puts frames at va; write says whether the chip may write them.
	Map(va uint64, frames []uint64, write bool) error
	// Unmap takes n pages at va away. Work that uses them must be over; the
	// next piece of work forgets what the chip remembers of them.
	Unmap(va uint64, n int) error
	// Close gives the tables back; the pages mapped are their owner's.
	Close()
}

// way is how an engine is given work. e.mu is held for all but newContext,
// dropContext and first.
type way interface {
	// start readies the engine, at first and after a reset.
	start()
	// stop brings it to a rest before a reset.
	stop()
	// first runs the engine's first work, for contexts to start from.
	first() error

	newContext(c *Context) error
	dropContext(c *Context)
	// release has the chip let go of c, whose work is over.
	release(c *Context)

	// batch is the commands that run those at va; trusted ones are at a
	// global address and were looked through (parser.go).
	batch(va uint64, trusted bool) []uint32
	// fits says whether there is room for body; add takes it for w.
	fits(c *Context, body []uint32) bool
	add(w *work, body []uint32)
	// most is how many pieces of work may be given at once.
	most() int
	give(c *Context, ws []*work)
	// out is true when the chip has no context of ours any more.
	out() bool
}

func (f Family) gen() gen {
	if f == haswell {
		return &gen7{}
	}
	return &gen9{}
}
