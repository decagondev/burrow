package drm

// job.go - a change on its way to the screens: it waits for the work on its
// buffers, has the driver show them, and tells the program at the next
// picture.

import (
	"syscall"
	"time"

	"burrow/kernel/fs/devfs"
)

// job is a change on its way to the screens.
type job struct {
	k     *kms
	c     *Client
	parts []*part
}

type part struct {
	outChange
	n        *out
	old      screen
	retimed  bool
	event    bool
	reserved bool
	user     uint64
	seen     *Fence
	pending  chan struct{}
}

func (j *job) undo() {
	for _, p := range j.parts {
		if p.reserved {
			j.c.unreserve(32)
		}
		if p.seen != nil {
			p.seen.Signal(syscall.ECANCELED)
		}
	}
}

func (j *job) run() {
	for _, p := range j.parts {
		j.k.mu.Lock()
		fb := j.k.cur[p.n.index].primary.fb
		if fb != nil && p.picture && !p.explicit {
			p.waits = fb.Object.Resv.fences(false)
		}
		j.k.mu.Unlock()
		for _, f := range p.waits {
			<-f.done
		}
		j.k.showPart(j.c, p)
		if p.pending == nil {
			p.old.primary.fb.put()
			p.old.cursor.fb.put()
			continue
		}
		j.k.beat(p.n)
		t, _ := j.k.clock(p.n)
		j.await(p, t, t.at(Now())+1, seenLate)
	}
}

// seenLate is how many pictures a change may be late before it is believed.
const seenLate = 4

// await ends p's change with picture seq, or a later one if the screen
// still reads the old buffer then.
func (j *job) await(p *part, t ticker, seq uint64, left int) {
	t.after(seq, func(when time.Duration) {
		if b, ok := p.n.o.(Beat); ok && left > 0 && !b.Seen() {
			j.await(p, t, seq+1, left-1)
			return
		}
		j.seen(p, seq, when)
	})
}

// seen ends p's change: the picture is on the screen.
func (j *job) seen(p *part, seq uint64, when time.Duration) {
	p.old.primary.fb.put()
	p.old.cursor.fb.put()
	if p.seen != nil {
		p.seen.Signal(nil)
	}
	j.k.mu.Lock()
	if p.n.pending == p.pending {
		p.n.pending = nil
	}
	j.k.mu.Unlock()
	close(p.pending)
	if p.event {
		j.c.post(vblankEvent(TypeFlipComplete, p.user, int64(when), seq, p.n.crtc))
	}
}

func (k *kms) showPart(c *Client, p *part) {
	i := p.n.index
	k.show[i].Lock()
	defer k.show[i].Unlock()
	if !k.d.takeScreen(c) {
		return
	}
	k.mu.Lock()
	f := k.cur[i].frame()
	k.mu.Unlock()
	f.Fresh, f.Dirty, f.CursorFresh = p.picture, p.dirty, p.cursorFresh
	if p.old.primary.fb != f.FB || p.retimed {
		f.Dirty = nil
	}
	if err := p.n.o.Show(f); err != nil && k.d.Log != nil {
		k.d.Log(p.n.name() + ": show: " + err.Error())
	}
}

// frame is s for a driver.
func (s *screen) frame() Frame {
	if !s.active {
		return Frame{}
	}
	f := Frame{On: true, Mode: *modeOf(s.mode), FB: s.primary.fb, Cursor: s.cursor.fb}
	p, c := &s.primary, &s.cursor
	f.Src = Rect{int(p.src[0] >> 16), int(p.src[1] >> 16), int(p.src[2] >> 16), int(p.src[3] >> 16)}
	f.CursorX, f.CursorY, f.HotX, f.HotY = int(c.x), int(c.y), int(c.hotX), int(c.hotY)
	return f
}

// redraw shows fb again where it is shown.
func (k *kms) redraw(c *Client, fb *Framebuffer, dirty []Rect) error {
	for i, n := range k.outs {
		k.mu.Lock()
		has := k.cur[i].active && k.cur[i].primary.fb == fb
		k.mu.Unlock()
		if !has {
			continue
		}
		k.show[i].Lock()
		k.mu.Lock()
		has = k.cur[i].primary.fb == fb
		f := k.cur[i].frame()
		k.mu.Unlock()
		f.Fresh, f.Dirty = true, dirty
		var err error
		if has && k.d.takeScreen(c) {
			err = n.o.Show(f)
		}
		k.show[i].Unlock()
		if err != nil {
			return syscall.EIO
		}
	}
	return nil
}

// hide takes fb, whose number has gone, off every screen.
func (k *kms) hide(fb *Framebuffer) {
	k.d.mu.Lock()
	c := k.d.shown
	k.d.mu.Unlock()
	if c == nil {
		return
	}
	k.transact(c, noCaller{}, options{modeset: true}, func(tx *change) error {
		for i := range tx.next {
			for _, p := range []*planeState{&tx.next[i].primary, &tx.next[i].cursor} {
				if p.fb == fb {
					p.fb, p.on = nil, false
					tx.outs[i].touched, tx.outs[i].cursorFresh = true, true
					tx.outs[i].picture = tx.outs[i].picture || p == &tx.next[i].primary
				}
			}
		}
		return nil
	})
}

// noCaller is for changes no program asks for.
type noCaller struct{ devfs.Caller }

func (noCaller) Wait(ready <-chan struct{}) error { <-ready; return nil }
