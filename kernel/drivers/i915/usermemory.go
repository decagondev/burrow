package i915

// usermemory.go - a buffer that is a program's own memory (userptr): the
// pages stay where they are while the buffer lives, even if the program
// gives the addresses back.

import (
	"syscall"

	"burrow/kernel/drm"
	"burrow/kernel/fs/devfs"
)

const (
	userReadOnly = 1 << 0
	userProbe    = 1 << 1 // it is always looked at first
)

// userPages is such memory as a drm.Memory; nobody maps or copies it.
type userPages struct {
	frames  []uint64
	release func()
}

func (*userPages) ReadAt([]byte, int64) (int, error)  { return 0, syscall.EINVAL }
func (*userPages) WriteAt([]byte, int64) (int, error) { return 0, syscall.EINVAL }
func (m *userPages) Frames() ([]uint64, error)        { return m.frames, nil }
func (m *userPages) Release()                         { m.release() }

func (s *session) userMemory(c *drm.Client, q *gemUserMemory, u devfs.Caller) error {
	if q.Flags&^(userReadOnly|userProbe) != 0 || q.Size == 0 || (q.At|q.Size)%pageBytes != 0 {
		return syscall.EINVAL
	}
	readOnly := q.Flags&userReadOnly != 0
	if readOnly && s.g.gen.shared() {
		return syscall.ENODEV // Haswell cannot keep a page from being written
	}
	frames, release, err := u.Pin(q.At, q.Size, !readOnly)
	if err != nil {
		return err
	}
	o, err := c.Device().NewObjectOf(&userPages{frames, release}, int64(q.Size))
	if err != nil {
		release()
		return err
	}
	defer o.Unref()
	o.Priv = &bo{caching: cachingCached, readOnly: readOnly}
	q.Handle, err = c.Handle(o)
	return err
}
