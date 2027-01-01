package i915

// submit.go - the last steps of a program's work (execbuffer.go): every
// buffer comes to its place, and the engine gets the commands, before
// anything else can change place.

import (
	"errors"
	"syscall"

	"burrow/kernel/drm"
)

// submit gives the engine the work once what comes before it is over.
func (t *task) submit(slot int) (*drm.Fence, error) {
	if err := t.before(t.first); err != nil {
		return nil, err
	}
	p := t.p
	p.mu.Lock()
	defer p.mu.Unlock()
	hw, err := p.engine(t.engine, slot)
	if err != nil {
		return nil, err
	}
	if n := len(p.sent) - maxSent; n >= 0 {
		if err := drm.WaitAll(p.sent[:n+1], t.u); err != nil {
			return nil, err
		}
		p.sent = append(p.sent[:0], p.sent[n+1:]...)
	}
	for {
		f, err := t.place(hw)
		var used errUsed
		if !errors.As(err, &used) {
			if err == nil {
				p.sent = append(p.sent, f)
			}
			return f, err
		}
		if err := drm.WaitAll(used.by, t.u); err != nil {
			return nil, err
		}
	}
}

// before waits for fs, but for the engine's own work: it does that first.
func (t *task) before(fs []*drm.Fence) error {
	for _, f := range fs {
		if f.Driver == fenceDriver && f.Timeline == t.engine.class.name {
			continue
		}
		if err := drm.WaitAll([]*drm.Fence{f}, t.u); err != nil {
			return err
		}
	}
	return nil
}

// place puts every buffer where the work wants it and gives the work to
// the engine, before anything else can change place.
func (t *task) place(hw *Context) (*drm.Fence, error) {
	g, r := t.s.g, t.p.room.Load()
	g.placeMu.Lock()
	defer g.placeMu.Unlock()
	if t.named != nil {
		if err := t.settle(r); err != nil {
			return nil, err
		}
		return t.run(hw)
	}
	for _, b := range t.bufs {
		if err := r.put(b.o, b.va); err != nil {
			if err == errTop {
				err = syscall.EINVAL
			}
			return nil, err
		}
	}
	for _, b := range t.bufs {
		if !r.has(b.o, b.va) { // two of them in one place
			return nil, syscall.ENOSPC
		}
	}
	return t.run(hw)
}

// run gives the engine the work; every buffer is where it says.
func (t *task) run(hw *Context) (*drm.Fence, error) {
	batch := t.bufs[t.batch]
	at, trusted := batch.va+t.start, false
	if t.named != nil && t.length != 0 {
		var err error
		if t.copy, trusted, err = t.s.g.shadow(batch.o.Mem.ReadAt, int64(t.start), t.length); err != nil {
			return nil, err
		}
		if trusted {
			at = uint64(t.copy.at)
		}
	}
	f, err := hw.add(hw.e.way.batch(at, trusted))
	if err != nil {
		return nil, err
	}
	for _, b := range t.bufs {
		b.o.Resv.Add(f, b.write)
	}
	return f, nil
}
