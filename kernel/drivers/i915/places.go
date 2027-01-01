package i915

// places.go - where a program's buffers are in its addresses. iris picks
// the address of every buffer itself and says it with each piece of work;
// it stays there until the work is over and the buffer's handle closed, or
// another is to come to the same place.

import (
	"errors"
	"sort"
	"sync/atomic"
	"syscall"
	"time"

	"burrow/kernel/drm"
)

// room is a set of addresses and what is there. Contexts and programs'
// numbers for it hold it; the last one lets it go.
type room struct {
	g     *GPU
	space *Space
	refs  atomic.Int32

	placed []*place // g.placeMu; by address, never overlapping
}

// place is a buffer in a room.
type place struct {
	r  *room
	o  *drm.Object
	va uint64
	n  uint64 // bytes
}

func (g *GPU) newRoom() (*room, error) {
	s, err := g.NewSpace()
	if err != nil {
		return nil, syscall.ENOMEM
	}
	r := &room{g: g, space: s}
	r.refs.Store(1)
	return r, nil
}

// ref is for one who knows that another holds r meanwhile; held tries.
func (r *room) ref() { r.refs.Add(1) }

func (r *room) held() bool {
	for {
		n := r.refs.Load()
		if n == 0 {
			return false
		}
		if r.refs.CompareAndSwap(n, n+1) {
			return true
		}
	}
}

// unref may be called once no work in r is left from its caller.
func (r *room) unref() {
	if r.refs.Add(-1) != 0 {
		return
	}
	g := r.g
	g.placeMu.Lock()
	for _, p := range r.placed {
		p.forget()
	}
	r.placed = nil
	g.placeMu.Unlock()
	r.space.Close()
}

// forget takes p from its buffer's list.
func (p *place) forget() {
	b := boOf(p.o)
	for i, q := range b.places {
		if q == p {
			b.places = append(b.places[:i], b.places[i+1:]...)
			return
		}
	}
}

// from is the index of the first place that ends after va.
func (r *room) from(va uint64) int {
	return sort.Search(len(r.placed), func(i int) bool { return r.placed[i].va+r.placed[i].n > va })
}

// errUsed is a place whose buffer the chip still uses; wait for it.
type errUsed struct{ by []*drm.Fence }

func (errUsed) Error() string { return "i915: the place is in use" }

var errTop = errors.New("i915: past the last address")

// put makes o be at va. g.placeMu is held. errUsed: another is there, or o
// is elsewhere, and work with it goes on.
func (r *room) put(o *drm.Object, va uint64) error {
	n := uint64(o.Bytes)
	if va%pageBytes != 0 || va >= 1<<spaceBits || n > 1<<spaceBits-va {
		return errTop
	}
	b := boOf(o)
	if r.has(o, va) {
		return nil
	}
	for _, p := range b.places {
		if p.r == r {
			if err := p.take(); err != nil {
				return err
			}
			break
		}
	}
	for i := r.from(va); i < len(r.placed) && r.placed[i].va < va+n; i = r.from(va) {
		if err := r.placed[i].take(); err != nil {
			return err
		}
	}
	if err := b.pages(o); err != nil {
		return err
	}
	if err := r.space.Map(va, b.frames, !b.readOnly); err != nil {
		r.space.Unmap(va, len(b.frames))
		return syscall.ENOMEM
	}
	p := &place{r, o, va, n}
	i := r.from(va)
	r.placed = append(r.placed, nil)
	copy(r.placed[i+1:], r.placed[i:])
	r.placed[i] = p
	b.places, b.placed = append(b.places, p), true
	return nil
}

// take removes p, unless its buffer is in use.
func (p *place) take() error {
	if f := p.o.Resv.Fences(true); !drm.Over(f) {
		return errUsed{f}
	}
	p.drop()
	return nil
}

// drop removes p: no work uses it. g.placeMu is held.
func (p *place) drop() {
	r := p.r
	r.space.Unmap(p.va, int(p.n/pageBytes))
	if i := r.from(p.va); i < len(r.placed) && r.placed[i] == p {
		r.placed = append(r.placed[:i], r.placed[i+1:]...)
	}
	p.forget()
}

// Forget is drm's word that nobody uses o any more; its memory goes next,
// so the chip must not remember where it was.
func (g *GPU) Forget(o *drm.Object) {
	g.placeMu.Lock()
	defer g.placeMu.Unlock()
	b, ok := o.Priv.(*bo)
	if !ok {
		return
	}
	for len(b.places) > 0 {
		b.places[0].drop()
	}
	if b.placed {
		g.forgetAddresses()
	}
}

// leave takes o out of r soon: when the chip is done with it.
func (r *room) leave(o *drm.Object) {
	g := r.g
	g.placeMu.Lock()
	defer g.placeMu.Unlock()
	for _, p := range boOf(o).places {
		if p.r != r {
			continue
		}
		if err, used := p.take().(errUsed); used {
			go func() {
				for _, f := range err.by {
					<-f.Done()
				}
				r.leave(o)
			}()
		}
		return
	}
}

const forgetWait = 4 * time.Millisecond

// forgetAddresses has the engines at work forget every address they
// remember: a page is about to be someone else's, and a program may use an
// address it no longer has (CVE-2022-0330). Every piece of work starts by
// forgetting them, so an engine at rest need not be told.
func (g *GPU) forgetAddresses() {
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

func (e *Engine) working() bool { e.mu.Lock(); defer e.mu.Unlock(); return e.busy }

// has says whether o is at va. g.placeMu is held.
func (r *room) has(o *drm.Object, va uint64) bool {
	for _, p := range boOf(o).places {
		if p.r == r && p.va == va {
			return true
		}
	}
	return false
}
