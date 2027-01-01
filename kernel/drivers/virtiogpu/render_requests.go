package virtiogpu

// render_requests.go - the answers to Mesa's requests (requests.go), one
// function each, over the program's context (render.go).

import (
	"syscall"
	"time"

	"burrow/kernel/drm"
	"burrow/kernel/fs/devfs"
)

const waitLimit = 15 * time.Second // as Linux's virtgpu

func (s *session) getparam(_ *drm.Client, q *getparam, u devfs.Caller) error {
	if q.Param == 0 || q.Param > paramsKnown {
		return syscall.EINVAL
	}
	v := make([]byte, 4)
	if s != nil {
		switch q.Param {
		case param3D, paramCapsFix:
			v[0] = 1
		case paramCapsets:
			for _, c := range s.g.capsets {
				v[c.id/8] |= 1 << (c.id % 8)
			}
		}
	}
	return u.Out(q.Value, v) // the value is an address, as Linux has it
}

func (s *session) getCaps(_ *drm.Client, q *getCaps, u devfs.Caller) error {
	if s == nil {
		return syscall.ENOSYS
	}
	for _, c := range s.g.capsets {
		if c.id == q.ID && c.version >= q.Version {
			return u.Out(q.Addr, c.data[:min(len(c.data), int(q.Size))])
		}
	}
	return syscall.EINVAL
}

func (s *session) resourceCreate(c *drm.Client, q *resourceCreate, _ devfs.Caller) error {
	if s == nil {
		return syscall.EINVAL
	}
	if q.Size > resourceBytesMax {
		return syscall.EINVAL
	}
	o, err := c.Device().NewObject(int64(max(q.Size, pageBytes)))
	if err != nil {
		return err
	}
	defer o.Unref() // the handle keeps it
	frames, err := o.Mem.Frames()
	if err != nil {
		return syscall.ENOMEM
	}
	p := &picture{id: s.g.resource(), drawn: true}
	create := command(cmdCreate3D, p.id, q.Target, q.Format, q.Bind, q.Width, q.Height, q.Depth, q.ArraySize, q.LastLevel, q.Samples, q.Flags, uint32(0))
	if err := s.g.createAs(p, create, runs(frames)); err != nil {
		return syscall.EINVAL // the host refuses such a resource
	}
	o.Priv = p
	if q.Bo, err = c.Handle(o); err != nil {
		return err
	}
	q.Resource, q.Stride = p.id, 0
	return nil
}

func (s *session) resourceInfo(c *drm.Client, q *resourceInfo, _ devfs.Caller) error {
	o := c.Object(q.Bo)
	if o == nil {
		return syscall.ENOENT
	}
	defer o.Unref()
	p, ok := o.Priv.(*picture)
	if !ok {
		return syscall.EINVAL
	}
	q.Resource, q.Size, q.BlobMem = p.id, uint32(o.Bytes), 0
	return nil
}

func mapBuffer(c *drm.Client, q *mapReq, _ devfs.Caller) error {
	o := c.Object(q.Handle)
	if o == nil {
		return syscall.ENOENT
	}
	defer o.Unref()
	q.Offset = o.MapOffset()
	return nil
}

func (s *session) transferTo(c *drm.Client, q *transfer, _ devfs.Caller) error {
	return s.transfer(c, q, cmdTransferTo3D)
}

func (s *session) transferFrom(c *drm.Client, q *transfer, _ devfs.Caller) error {
	return s.transfer(c, q, cmdTransferFrom3D)
}

// transfer has the host copy a box between its copy of a resource and ours.
func (s *session) transfer(c *drm.Client, q *transfer, way uint32) error {
	if s == nil {
		return syscall.ENOSYS
	}
	o := c.Object(q.Bo)
	if o == nil {
		return syscall.ENOENT
	}
	defer o.Unref()
	p, ok := o.Priv.(*picture)
	if !ok {
		return syscall.EINVAL
	}
	b := q.Box
	f, err := s.start(command(way, b.X, b.Y, b.Z, b.W, b.H, b.D, uint64(q.Offset), p.id, q.Level, q.Stride, q.LayerStride))
	if err != nil {
		return err
	}
	o.Resv.Add(f, true)
	return nil
}

// wait waits for all work on a buffer.
func (s *session) wait(c *drm.Client, q *waitReq, u devfs.Caller) error {
	o := c.Object(q.Handle)
	if o == nil {
		return syscall.ENOENT
	}
	defer o.Unref()
	fences := o.Resv.Fences(true)
	if q.Flags&waitNowait != 0 {
		if !drm.Over(fences) {
			return syscall.EBUSY
		}
		return nil
	}
	return drm.WaitAll(fences, until(u, time.Now().Add(waitLimit)))
}

// limited is a Caller that waits no longer than to its end.
type limited struct {
	devfs.Caller
	end time.Time
}

func until(u devfs.Caller, end time.Time) devfs.Caller { return limited{u, end} }

func (l limited) Wait(ready <-chan struct{}) error {
	either := make(chan struct{})
	late := time.NewTimer(time.Until(l.end))
	defer late.Stop()
	gone := make(chan struct{})
	defer close(gone)
	go func() {
		defer close(either)
		select {
		case <-ready:
		case <-late.C:
		case <-gone:
		}
	}()
	if err := l.Caller.Wait(either); err != nil {
		return err
	}
	select {
	case <-ready:
		return nil
	default:
		return syscall.EBUSY
	}
}
