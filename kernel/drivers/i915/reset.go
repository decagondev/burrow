package i915

// reset.go - work that takes too long or is nonsense. An engine is
// reset alone: the other goes on. Whose work it was loses its context;
// everyone else's work runs after. Order and waits are those of Linux's
// intel_reset.c (MIT licence).

import (
	"fmt"
	"syscall"
	"time"
)

const (
	stopWait  = 10 * time.Millisecond
	readyWait = 700 * time.Microsecond
	resetWait = 20 * time.Millisecond
	settle    = 50 * time.Microsecond
)

// resetChip resets the parts named. Twice, as the first can be reported done
// before its registers are at rest.
func (g *GPU) resetChip(parts uint32) error {
	for range 2 {
		g.regs.W32(regReset, parts)
		if !g.wait(regReset, parts, 0, resetWait) {
			return fmt.Errorf("i915: reset %#x does not end", parts)
		}
	}
	pause(settle)
	return nil
}

// late is the watch's: turn is what the engine was at when it was set.
func (e *Engine) late(turn uint64) {
	e.look(false) // an interrupt may have been lost
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.turn != turn || !e.busy {
		return
	}
	if len(e.running) == 0 {
		e.g.log.Warnf("%s engine: does not give a finished context back", e.class.name)
	} else {
		e.g.log.Warnf("%s engine: context %d has run for %v; %s", e.class.name, e.running[0].c.id, e.g.hangAfter, e.State())
	}
	if f, ok := e.g.gen.fault(e.g, e.class); ok {
		e.g.log.Warnf("%s engine: %v", e.class.name, f)
	}
	e.reset()
	e.next()
}

// failed is the engine's word that it met something it cannot carry out.
func (e *Engine) failed() {
	e.mu.Lock()
	defer e.mu.Unlock()
	errs := e.r(ringErrors)
	if errs&errInstruction == 0 || !e.busy {
		return
	}
	e.finished() // what came before it counts
	if len(e.running) > 0 {
		e.g.log.Warnf("%s engine: context %d: a command it does not know; %s", e.class.name, e.running[0].c.id, e.State())
	}
	e.reset()
	e.next()
}

// reset stops the engine and starts it again without what it was at.
// e.mu is held.
func (e *Engine) reset() {
	g := e.g
	g.resetMu.Lock()
	defer g.resetMu.Unlock()
	g.resets.Add(1)
	if len(e.running) > 0 {
		e.condemn(e.running[0].c)
	}
	e.way.stop()
	if err := g.resetChip(e.class.resetBit); err != nil {
		g.die(err)
		return
	}
	e.setBusy(false)
	e.room.Broadcast()
	e.way.start()
	g.log.Infof("%s engine: reset, going on with %d pieces of work", e.class.name, len(e.queue))
}

// die gives the chip up: everything asked of it fails from now on.
func (g *GPU) die(err error) {
	g.log.Errorf("%v: the chip is not used any more", err)
	g.dead.Store(true)
	for _, e := range g.engines {
		go e.giveUp()
	}
}

// giveUp fails everything an engine was asked for.
func (e *Engine) giveUp() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, w := range append(e.running, e.queue...) {
		w.c.broken = true
		w.fence.Signal(syscall.EIO)
	}
	e.running, e.queue = nil, nil
	e.setBusy(false)
	e.room.Broadcast()
}

// fault is an access to memory that the page tables do not allow.
type fault struct {
	addr   uint64
	global bool
	typ    uint32
}

func (f fault) String() string {
	whose := "its own"
	if f.global {
		whose = "the global"
	}
	return fmt.Sprintf("a fault at %#x of %s addresses (type %d)", f.addr, whose, f.typ)
}
