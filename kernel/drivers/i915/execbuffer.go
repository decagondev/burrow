package i915

// execbuffer.go - a program's work on its way to the engine: what it waits
// for first, where its buffers must be, and who is told when it is over.
// The render engine does the work of all programs in the order it comes, so
// only what is not its own work yet needs waiting for.

import (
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

	maxObjects = 1 << 16
	maxFences  = 1 << 12
	maxSent    = 32 // pieces of work of a context not over yet
	maxGuilty  = 3  // times a context that wants to go on may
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
	batch  int     // which of bufs has the commands,
	start  uint64  // and where in it
	length int     // and how many bytes; 0: the program does not say
	named  *named  // on Haswell (relocate.go)
	copy   *buffer // the commands, where the program cannot reach them (parser.go)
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
	if t.named != nil {
		t.tell()
	}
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
	if t.copy != nil {
		t.engine.working() // a work that is stopped is told so before the engine is reset
		t.s.g.table.drop(t.copy)
		t.copy = nil
	}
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
	if t.s.g.gen.shared() {
		err = t.namedBuffers(c, q, list)
	} else {
		err = t.fixedBuffers(c, list)
	}
	if err != nil {
		return err
	}
	for _, b := range t.bufs {
		if !b.async {
			t.first = append(t.first, b.o.Resv.Fences(b.write)...)
		}
	}
	if q.Flags&execFirst == 0 {
		t.batch = len(t.bufs) - 1
	}
	t.start, t.length = uint64(q.Start), int(q.Length)
	if t.start+max(uint64(q.Length), 8) > uint64(t.bufs[t.batch].o.Bytes) {
		return syscall.EINVAL
	}
	return nil
}

// fixedBuffers is for programs that place their buffers themselves.
func (t *task) fixedBuffers(c *drm.Client, list []execObject) error {
	seen := make(map[uint32]bool, len(list))
	size := t.s.g.size()
	for i := range list {
		x := &list[i]
		va := x.At & (size - 1)
		canonical := va
		if va >= size/2 {
			canonical |= ^(size - 1) // as the processor writes such an address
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
	}
	return nil
}
