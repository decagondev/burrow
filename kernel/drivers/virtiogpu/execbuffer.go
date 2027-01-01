package virtiogpu

// execbuffer.go - a program's commands on their way to the host: what they
// wait for first, and who is told when they are done. The host runs the
// commands of all programs in the order they come, so nothing else needs
// to wait for the buffers they name.

import (
	"syscall"

	"burrow/kernel/drm"
	"burrow/kernel/fs/devfs"
)

func (s *session) execbuffer(c *drm.Client, q *execbuffer, u devfs.Caller) error {
	if s == nil {
		return syscall.ENOSYS
	}
	if q.Flags&^execFlags != 0 || q.Size > commandMax || q.Size%4 != 0 {
		return syscall.EINVAL
	}
	stream, err := drm.InSlice[byte](u, q.Command, q.Size, commandMax)
	if err != nil {
		return err
	}
	handles, err := drm.InSlice[uint32](u, q.Bos, q.CountBos, maxHandles)
	if err != nil {
		return err
	}
	var bos []*drm.Object
	defer func() {
		for _, o := range bos {
			o.Unref()
		}
	}()
	for _, h := range handles {
		o := c.Object(h)
		if o == nil {
			return syscall.ENOENT
		}
		bos = append(bos, o)
	}
	after, err := s.syncobjs(c, q.Out, q.CountOut, q.SyncobjStride, u)
	if err != nil {
		return err
	}
	if err := s.before(c, q, u); err != nil {
		return err
	}
	f, err := s.start(append(command(cmdSubmit3D, q.Size, uint32(0)), stream...))
	if err != nil {
		return err
	}
	for _, o := range bos {
		o.Resv.Add(f, true)
	}
	for _, a := range after {
		if a.point != 0 {
			a.s.AddPoint(a.point, f)
		} else {
			a.s.Replace(f)
		}
	}
	if q.Flags&execFenceOut != 0 {
		q.FenceFD, err = u.Install(drm.NewSyncFile("virtio_gpu", f), "sync_file", true, false)
	}
	return err
}

// before waits for what the program said comes first.
func (s *session) before(c *drm.Client, q *execbuffer, u devfs.Caller) error {
	if q.Flags&execFenceIn != 0 {
		fences, err := drm.FencesOf(q.FenceFD, u)
		if err != nil {
			return syscall.EINVAL
		}
		if err := drm.WaitAll(fences, u); err != nil {
			return err
		}
	}
	first, err := s.syncobjs(c, q.In, q.CountIn, q.SyncobjStride, u)
	if err != nil {
		return err
	}
	for _, a := range first {
		fences, there := a.s.Find(a.point)
		if !there {
			return syscall.EINVAL
		}
		if err := drm.WaitAll(fences, u); err != nil {
			return err
		}
	}
	for _, a := range first {
		if a.reset {
			a.s.Replace(nil)
		}
	}
	return nil
}

// at is a sync object and a point of it.
type at struct {
	s     *drm.Syncobj
	point uint64
	reset bool
}

func (s *session) syncobjs(c *drm.Client, va uint64, n, stride uint32, u devfs.Caller) ([]at, error) {
	const bytes = 16
	if n == 0 {
		return nil, nil
	}
	if n > maxSyncobjs || stride < 8 {
		return nil, syscall.EINVAL
	}
	var out []at
	for i := range uint64(n) {
		b := make([]byte, bytes)
		if err := u.In(va+i*uint64(stride), b[:min(stride, bytes)]); err != nil {
			return nil, err
		}
		q := execSyncobj{le.Uint32(b), le.Uint32(b[4:]), le.Uint64(b[8:])}
		obj := c.Syncobj(q.Handle)
		if obj == nil || q.Flags&^syncobjReset != 0 {
			return nil, syscall.EINVAL
		}
		out = append(out, at{obj, q.Point, q.Flags&syncobjReset != 0})
	}
	return out, nil
}
