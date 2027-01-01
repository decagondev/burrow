package drm

// syncobj.go - sync objects: boxes a program keeps fences in, and hands to
// the device as "wait for this, signal that". A plain one holds one fence;
// a timeline holds points, each over when all up to it are. Waiting for
// them is syncwait.go's.

import (
	"sync"
	"syscall"

	"burrow/kernel/fs/devfs"
)

const maxSyncHandles = 65536

type point struct {
	value uint64
	fence *Fence
}

// Syncobj is one sync object, perhaps known to several programs.
type Syncobj struct {
	mu      sync.Mutex
	points  []point // by value; those over at the front are folded into past
	past    uint64  // the last value known to be over
	some    bool    // a fence was ever put in since the last reset
	changed chan struct{}
}

func newSyncobj() *Syncobj { return &Syncobj{changed: make(chan struct{})} }

func (s *Syncobj) changedLocked() { close(s.changed); s.changed = make(chan struct{}) }

// Replace makes f the only fence; nil empties it.
func (s *Syncobj) Replace(f *Fence) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.points, s.past, s.some = nil, 0, f != nil
	if f != nil {
		s.points = []point{{0, f}}
	}
	s.changedLocked()
}

// AddPoint puts f at value.
func (s *Syncobj) AddPoint(value uint64, f *Fence) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n := len(s.points); n > 0 { // out of order: as Linux, no earlier than the last
		value = max(value, s.points[n-1].value)
	}
	s.points, s.some = append(s.points, point{max(value, s.past), f}), true
	s.foldLocked()
	s.changedLocked()
}

// foldLocked forgets points that are over; the last one stays for its error
// and for a plain object.
func (s *Syncobj) foldLocked() {
	for len(s.points) > 0 && s.points[0].fence.IsDone() {
		s.past = s.points[0].value
		if len(s.points) == 1 {
			return
		}
		s.points = s.points[1:]
	}
}

// Find is what value waits for (0: everything so far); false when no such
// point has been put in yet.
func (s *Syncobj) Find(value uint64) ([]*Fence, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.findLocked(value)
}

func (s *Syncobj) findLocked(value uint64) ([]*Fence, bool) {
	s.foldLocked()
	if !s.some {
		return nil, false
	}
	if value != 0 && value <= s.past {
		return nil, true
	}
	var out []*Fence
	for _, p := range s.points {
		out = append(out, p.fence)
		if value != 0 && p.value >= value {
			return out, true
		}
	}
	return out, value == 0
}

// last is the newest point over, or with submitted the newest put in.
func (s *Syncobj) last(submitted bool) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.foldLocked()
	if n := len(s.points); submitted && n > 0 {
		return s.points[n-1].value
	}
	return s.past
}

// Syncobj is handle h's, or nil.
func (c *Client) Syncobj(h uint32) *Syncobj {
	c.syncMu.Lock()
	defer c.syncMu.Unlock()
	return c.syncobjs[h]
}

func (c *Client) addSyncobj(s *Syncobj) uint32 {
	c.syncMu.Lock()
	defer c.syncMu.Unlock()
	for c.nextSync++; c.nextSync == 0 || c.syncobjs[c.nextSync] != nil; c.nextSync++ {
	}
	c.syncobjs[c.nextSync] = s
	return c.nextSync
}

func (c *Client) syncobjCreate(q *SyncobjCreate, _ devfs.Caller) error {
	if q.Flags&^SyncobjCreateSignaled != 0 {
		return syscall.EINVAL
	}
	s := newSyncobj()
	if q.Flags != 0 {
		s.Replace(signalled())
	}
	q.Handle = c.addSyncobj(s)
	return nil
}

func (c *Client) syncobjDestroy(q *SyncobjDestroy, _ devfs.Caller) error {
	c.syncMu.Lock()
	defer c.syncMu.Unlock()
	if q.Pad != 0 || c.syncobjs[q.Handle] == nil {
		return syscall.EINVAL
	}
	delete(c.syncobjs, q.Handle)
	return nil
}

// syncobjFile is one shared by descriptor.
type syncobjFile struct{ s *Syncobj }

func (syncobjFile) Read([]byte) (int, error)  { return 0, syscall.EINVAL }
func (syncobjFile) Write([]byte) (int, error) { return 0, syscall.EINVAL }

func (c *Client) syncobjToFD(q *SyncobjHandle, u devfs.Caller) (err error) {
	s := c.Syncobj(q.Handle)
	switch {
	case q.Pad != 0 || q.Flags&^SyncobjHandleToFdFlagsExportSyncFile != 0 || s == nil:
		return syscall.EINVAL
	case q.Flags == 0:
		q.Fd, err = u.Install(syncobjFile{s}, "syncobj_file", true, false)
		return err
	}
	fences, ok := s.Find(0)
	if !ok {
		return syscall.EINVAL
	}
	if len(fences) == 0 {
		fences = []*Fence{signalled()}
	}
	q.Fd, err = u.Install(NewSyncFile("syncobj", fences...), "sync_file", true, false)
	return err
}

func (c *Client) syncobjFromFD(q *SyncobjHandle, u devfs.Caller) error {
	if q.Pad != 0 || q.Flags&^SyncobjFdToHandleFlagsImportSyncFile != 0 {
		return syscall.EINVAL
	}
	if q.Flags != 0 {
		fences, err := fencesOf(q.Fd, u)
		if err != nil {
			return syscall.EINVAL
		}
		s := c.Syncobj(q.Handle)
		if s == nil {
			return syscall.ENOENT
		}
		s.Replace(joined(fences))
		return nil
	}
	f, release := u.File(q.Fd)
	if f == nil {
		return syscall.EINVAL
	}
	defer release()
	sf, ok := f.(syncobjFile)
	if !ok {
		return syscall.EINVAL
	}
	q.Handle = c.addSyncobj(sf.s)
	return nil
}

// joined is one fence for all of fs.
func joined(fs []*Fence) *Fence {
	switch len(fs) {
	case 0:
		return signalled()
	case 1:
		return fs[0]
	}
	all := NewFence("drm", "joined", NewContext(), 1)
	go func() {
		var err error
		for _, f := range fs {
			<-f.done
			if f.err != nil {
				err = f.err
			}
		}
		all.Signal(err)
	}()
	return all
}

// syncobjsAt are the client's of the n handles at va.
func (c *Client) syncobjsAt(va uint64, n uint32, u devfs.Caller) ([]*Syncobj, error) {
	hs, err := inSlice[uint32](u, va, n, maxSyncHandles)
	if err != nil {
		return nil, err
	}
	out := make([]*Syncobj, len(hs))
	for i, h := range hs {
		if out[i] = c.Syncobj(h); out[i] == nil {
			return nil, syscall.ENOENT
		}
	}
	return out, nil
}
