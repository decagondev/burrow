package drm

// change.go - a change of the screens, as Linux's atomic commits are: it is
// written into a copy of the state, checked as a whole, and then either
// made or not. Every older request (legacy.go) is one of these too. A
// screen takes one change for each picture: the next one waits, or is told
// EBUSY.

import (
	"bytes"
	"slices"
	"syscall"
	"unsafe"

	"burrow/kernel/fs/devfs"
)

// outChange is what a change does to one output beside its state.
type outChange struct {
	touched     bool // anything at all
	picture     bool // more than the cursor
	cursorFresh bool
	dirty       []Rect
	waits       []*Fence
	explicit    bool   // the program said what to wait for
	fencePtr    uint64 // where it wants a fence for when this is seen
}

type change struct {
	k      *kms
	c      *Client
	u      devfs.Caller
	legacy bool // an older request: it may do what an atomic one may not
	next   []screen
	outs   []outChange
}

// options are how a change is to be made.
type options struct {
	test, nonblock, modeset, legacy bool
	event                           bool
	user                            uint64
}

// transact has build write a change, and makes it.
func (k *kms) transact(c *Client, u devfs.Caller, o options, build func(*change) error) error {
	for {
		k.mu.Lock()
		tx := &change{k: k, c: c, u: u, legacy: o.legacy, next: slices.Clone(k.cur), outs: make([]outChange, len(k.outs))}
		err := build(tx)
		if err == nil {
			err = tx.check(o)
		}
		if err != nil || o.test {
			k.mu.Unlock()
			return err
		}
		if busy := tx.busy(o); busy != nil {
			k.mu.Unlock()
			if o.nonblock {
				return syscall.EBUSY
			}
			if err := u.Wait(busy); err != nil {
				return err
			}
			continue
		}
		j, err := tx.commit(o)
		k.mu.Unlock()
		if err != nil {
			return err
		}
		if o.nonblock {
			go j.run()
			return nil
		}
		j.run()
		for _, p := range j.parts {
			if p.pending != nil {
				<-p.pending // seen, one picture later at most
			}
		}
		return nil
	}
}

// paced: output i's change counts as its picture's, not only as the cursor's.
func (tx *change) paced(i int, o options) bool {
	oc := &tx.outs[i]
	return oc.touched && (oc.picture || o.event || oc.fencePtr != 0)
}

func (tx *change) busy(o options) <-chan struct{} {
	for i, n := range tx.k.outs {
		if tx.paced(i, o) && n.pending != nil {
			return n.pending
		}
	}
	return nil
}

func sameMode(a, b *blob) bool {
	return a == b || a != nil && b != nil && bytes.Equal(a.data, b.data)
}

func modeOf(b *blob) *ModeInfo { return (*ModeInfo)(unsafe.Pointer(&b.data[0])) }

// check is whether the change may be made.
func (tx *change) check(o options) error {
	any := false
	for i, n := range tx.k.outs {
		if !tx.outs[i].touched {
			continue
		}
		any = true
		old, s := &tx.k.cur[i], &tx.next[i]
		if s.linked != (s.mode != nil) || s.active && s.mode == nil {
			return syscall.EINVAL // a timing and a connector go together
		}
		if (s.active != old.active || s.linked != old.linked || !sameMode(s.mode, old.mode)) && !o.modeset {
			return syscall.EINVAL
		}
		if !sameMode(s.mode, old.mode) && s.mode != nil && !n.o.ModeOK(modeOf(s.mode)) {
			return syscall.EINVAL
		}
		if err := tx.checkPrimary(n, s); err != nil {
			return err
		}
		if err := tx.checkCursor(n, s); err != nil {
			return err
		}
	}
	if o.event && !any {
		return syscall.EINVAL
	}
	return nil
}

func (tx *change) checkPrimary(n *out, s *screen) error {
	p := &s.primary
	if p.on != (p.fb != nil) {
		return syscall.EINVAL
	}
	if p.fb == nil || s.mode == nil {
		if p.fb != nil {
			return syscall.EINVAL
		}
		return nil
	}
	m := modeOf(s.mode)
	w, h := uint32(m.Hdisplay), uint32(m.Vdisplay)
	switch {
	case !slices.Contains(n.formats[0], p.fb.Format):
		return syscall.EINVAL
	case p.x != 0 || p.y != 0 || p.w != w || p.h != h: // no driver here puts it elsewhere
		return syscall.EINVAL
	case p.src[2] != w<<16 || p.src[3] != h<<16: // or scales it
		return syscall.ERANGE
	}
	return p.fits()
}

// fits: the part shown is inside its framebuffer.
func (p *planeState) fits() error {
	if uint64(p.src[0])+uint64(p.src[2]) > uint64(p.fb.Width)<<16 || uint64(p.src[1])+uint64(p.src[3]) > uint64(p.fb.Height)<<16 {
		return syscall.ENOSPC
	}
	return nil
}

func (tx *change) checkCursor(n *out, s *screen) error {
	p := &s.cursor
	if p.on != (p.fb != nil) {
		return syscall.EINVAL
	}
	if p.fb == nil {
		return nil
	}
	most := tx.k.d.info.Cursor
	switch {
	case !slices.Contains(n.formats[1], p.fb.Format) || p.fb.Width > most[0] || p.fb.Height > most[1]:
		return syscall.EINVAL
	case p.src[2] != p.w<<16 || p.src[3] != p.h<<16:
		return syscall.ERANGE
	}
	return p.fits()
}

// setMode is MODE_ID's.
func (tx *change) setMode(s *screen, id uint32) error {
	if id == 0 {
		s.mode = nil
		return nil
	}
	b := tx.k.blob(id)
	if b == nil || len(b.data) != int(unsafe.Sizeof(ModeInfo{})) {
		return syscall.EINVAL
	}
	s.mode = b
	return nil
}

// setFB is FB_ID's, for the primary plane (0) or the cursor (1).
func (tx *change) setFB(n *out, s *screen, i int, id uint32) error {
	fb := tx.k.fbs[id]
	if fb == nil && id != 0 {
		return syscall.EINVAL
	}
	s.plane(i).fb = fb
	if i == 1 {
		tx.outs[n.index].cursorFresh = true
	}
	return nil
}

func (tx *change) waitFor(n *out, fd int32) error {
	if fd == -1 {
		return nil
	}
	fs, err := fencesOf(fd, tx.u)
	if err != nil {
		return syscall.EINVAL
	}
	oc := &tx.outs[n.index]
	oc.waits, oc.explicit = append(oc.waits, fs...), true
	return nil
}

func (tx *change) setDamage(n *out, plane int, id uint32) error {
	if id == 0 || plane == 1 {
		return nil
	}
	b := tx.k.blob(id)
	const one = int(unsafe.Sizeof(ModeRect{}))
	if b == nil || len(b.data) == 0 || len(b.data)%one != 0 {
		return syscall.EINVAL
	}
	for _, r := range unsafe.Slice((*ModeRect)(unsafe.Pointer(&b.data[0])), len(b.data)/one) {
		if r.X2 > r.X1 && r.Y2 > r.Y1 {
			tx.outs[n.index].dirty = append(tx.outs[n.index].dirty, Rect{int(r.X1), int(r.Y1), int(r.X2 - r.X1), int(r.Y2 - r.Y1)})
		}
	}
	return nil
}

// commit makes the change's state the screens' and returns what is left to
// do for it to be seen. Everything that can fail comes first.
func (tx *change) commit(o options) (*job, error) {
	k, j := tx.k, &job{k: tx.k, c: tx.c}
	for i, n := range k.outs {
		oc := &tx.outs[i]
		if !oc.touched {
			continue
		}
		p := &part{n: n, outChange: *oc, event: o.event, user: o.user, old: k.cur[i]}
		p.retimed = tx.next[i].active && (!k.cur[i].active || !sameMode(tx.next[i].mode, k.cur[i].mode))
		if o.event {
			if err := tx.c.reserve(32); err != nil {
				j.undo()
				return nil, err
			}
			p.reserved = true
		}
		j.parts = append(j.parts, p)
		if oc.fencePtr != 0 {
			p.seen = NewFence(k.d.info.Name, n.name(), uint64(n.crtc)<<32, n.tick.at(Now())+1)
			fd, err := tx.u.Install(NewSyncFile("out", p.seen), "sync_file", true, false)
			if err == nil {
				err = outSlice(tx.u, oc.fencePtr, []int32{fd})
			}
			if err != nil {
				j.undo()
				return nil, err
			}
		}
	}
	for _, p := range j.parts {
		i := p.n.index
		for _, fb := range []*Framebuffer{tx.next[i].primary.fb, tx.next[i].cursor.fb} {
			if fb != nil {
				fb.refs++
			}
		}
		k.cur[i] = tx.next[i]
		if p.retimed {
			p.n.tick.start(p.n.tick.at(Now()), *modeOf(k.cur[i].mode), Now())
		}
		if tx.paced(i, o) {
			p.pending = make(chan struct{})
			p.n.pending = p.pending
		}
	}
	return j, nil
}
