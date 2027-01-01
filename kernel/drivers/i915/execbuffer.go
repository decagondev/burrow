package i915

// execbuffer.go - a program's work on its way to the engine: what it waits
// for first, where its buffers must be, and who is told when it is over.
// The render engine does the work of all programs in the order it comes, so
// only what is not its own work yet needs waiting for.

import (
	"errors"
	"syscall"

	"burrow/kernel/drm"
	"burrow/kernel/fs/devfs"
)

const (
	execSlotMask   = 0x3F
	execRender     = 1 // and 0: the legacy names of the render engine
	execSecure     = 1 << 9
	execPinned     = 1 << 10
	execNoReloc    = 1 << 11
	execByIndex    = 1 << 12
	execFenceIn    = 1 << 16
	execFenceOut   = 1 << 17
	execFirst      = 1 << 18 // the commands are in the first buffer, not the last
	execFences     = 1 << 19
	execKnownFlags = execSlotMask | execPinned | execNoReloc | execByIndex | execFenceIn | execFenceOut | execFirst | execFences

	objectWrite  = 1 << 2
	objectPinned = 1 << 4
	objectPadded = 1 << 5
	objectAsync  = 1 << 6 // whoever else uses it: no waiting
	objectKnown  = 1<<8 - 1

	fenceWait, fenceSignal = 1, 2

	maxObjects     = 1 << 16
	maxFences      = 1 << 12
	maxSent        = 32 // pieces of work of a context not over yet
	maxGuilty      = 3  // times a context that wants to go on may
	addressSignBit = 1 << (spaceBits - 1)
)

// used is a buffer of one piece of work.
type used struct {
	o            *drm.Object
	va           uint64
	write, async bool
}

// task is an execbuffer on its way.
type task struct {
	s      *session
	u      devfs.Caller
	p      *program
	engine *Engine
	slot   int
	bufs   []used
	first  []*drm.Fence // what comes before it
	after  []*drm.Syncobj
	at     uint64 // where its commands are
}

func (q *execbuffer) check() error {
	switch {
	case q.Flags&execSecure != 0:
		return syscall.EPERM
	case q.Flags&^execKnownFlags != 0, q.Count == 0, q.Count > maxObjects,
		q.Flags&execFences == 0 && (q.CountFences != 0 || q.Fences != 0),
		q.DR1 != 0, q.DR4 != 0 && q.DR4 != ^uint32(0), (q.Start|q.Length)%8 != 0:
		return syscall.EINVAL
	}
	return nil
}

func (s *session) execbuffer(c *drm.Client, q *execbuffer, u devfs.Caller) error {
	if err := q.check(); err != nil {
		return err
	}
	t := &task{s: s, u: u, engine: s.g.engines[0]}
	var err error
	if t.p, err = s.program(uint32(q.Context)); err != nil {
		return err
	}
	if err = t.syncobjs(c, q); err != nil {
		return err
	}
	if q.Flags&execFenceIn != 0 {
		fs, err := drm.FencesOf(int32(uint32(q.FenceFD)), u)
		if err != nil {
			return syscall.EINVAL
		}
		t.first = append(t.first, fs...)
	}
	err = t.buffers(c, q)
	if err != nil {
		t.release()
		return err
	}
	f, err := t.submit(int(q.Flags & execSlotMask))
	if err != nil {
		t.release()
		return err
	}
	go func() {
		<-f.Done()
		t.release()
	}()
	for _, s := range t.after {
		s.Replace(f)
	}
	if q.Flags&execFenceOut != 0 {
		fd, err := u.Install(drm.NewSyncFile("i915", f), "sync_file", true, false)
		if err != nil {
			return err
		}
		q.FenceFD = q.FenceFD&0xFFFFFFFF | uint64(uint32(fd))<<32
	}
	return nil
}

func (t *task) release() {
	for _, b := range t.bufs {
		b.o.Unref()
	}
	t.bufs = nil
}

// syncobjs reads the list of sync objects to wait for and to signal.
func (t *task) syncobjs(c *drm.Client, q *execbuffer) error {
	if q.Flags&execFences == 0 {
		return nil
	}
	list, err := drm.InSlice[execFence](t.u, q.Fences, q.CountFences, maxFences)
	if err != nil {
		return err
	}
	for _, x := range list {
		s := c.Syncobj(x.Handle)
		switch {
		case x.Flags&^(fenceWait|fenceSignal) != 0:
			return syscall.EINVAL
		case s == nil:
			return syscall.ENOENT
		}
		if x.Flags&fenceWait != 0 {
			fs, there := s.Find(0)
			if !there {
				return syscall.EINVAL
			}
			t.first = append(t.first, fs...)
		}
		if x.Flags&fenceSignal != 0 {
			t.after = append(t.after, s)
		}
	}
	return nil
}

// buffers reads the list of buffers. The task holds them from then on.
func (t *task) buffers(c *drm.Client, q *execbuffer) error {
	list, err := drm.InSlice[execObject](t.u, q.Objects, q.Count, maxObjects)
	if err != nil {
		return err
	}
	seen := make(map[uint32]bool, len(list))
	for i := range list {
		x := &list[i]
		va := x.At & (1<<spaceBits - 1)
		canonical := va
		if va&addressSignBit != 0 {
			canonical |= ^uint64(1<<spaceBits - 1)
		}
		if x.Flags&^objectKnown != 0 || x.Flags&objectPinned == 0 || x.Relocations != 0 || // every address is the program's choice
			canonical != x.At || va%pageBytes != 0 || x.Alignment&(x.Alignment-1) != 0 || seen[x.Handle] {
			return syscall.EINVAL
		}
		seen[x.Handle] = true
		o := c.Object(x.Handle)
		if o == nil {
			return syscall.ENOENT
		}
		t.bufs = append(t.bufs, used{o, va, x.Flags&objectWrite != 0, x.Flags&objectAsync != 0})
		if x.Flags&objectPadded != 0 && x.Padded > uint64(o.Bytes) {
			return syscall.EINVAL
		}
		if x.Flags&objectAsync == 0 {
			t.first = append(t.first, o.Resv.Fences(x.Flags&objectWrite != 0)...)
		}
	}
	batch := t.bufs[len(t.bufs)-1]
	if q.Flags&execFirst != 0 {
		batch = t.bufs[0]
	}
	if uint64(q.Start)+max(uint64(q.Length), 8) > uint64(batch.o.Bytes) {
		return syscall.EINVAL
	}
	t.at = batch.va + uint64(q.Start)
	return nil
}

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
	f, err := hw.Run(t.at)
	if err != nil {
		return nil, err
	}
	for _, b := range t.bufs {
		b.o.Resv.Add(f, b.write)
	}
	return f, nil
}
