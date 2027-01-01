package drm

// syncfile.go - fences as a descriptor (<linux/sync_file.h>): poll says
// when they are over, two can be merged into one.

import (
	"syscall"
	"unsafe"

	"burrow/kernel/fs/devfs"
)

// SyncFile is such a descriptor's file.
type SyncFile struct {
	Name   string
	fences []*Fence // never changed
}

// NewSyncFile makes one of fs.
func NewSyncFile(name string, fs ...*Fence) *SyncFile { return &SyncFile{Name: name, fences: fs} }

// fencesOf are those of descriptor fd, which must be a sync file.
func fencesOf(fd int32, u devfs.Caller) ([]*Fence, error) {
	f, release := u.File(fd)
	if f == nil {
		return nil, syscall.EBADF
	}
	defer release()
	s, ok := f.(*SyncFile)
	if !ok {
		return nil, syscall.EINVAL
	}
	return s.fences, nil
}

// FencesOf is that for a driver's requests.
func FencesOf(fd int32, u devfs.Caller) ([]*Fence, error) { return fencesOf(fd, u) }

func (s *SyncFile) Read([]byte) (int, error)  { return 0, syscall.EINVAL }
func (s *SyncFile) Write([]byte) (int, error) { return 0, syscall.EINVAL }
func (s *SyncFile) Close() error              { return nil }

func (s *SyncFile) Poll() (int16, <-chan struct{}) {
	if done(s.fences) {
		return pollIn, make(chan struct{})
	}
	return 0, anyDone(s.fences)
}

// with copies a request's struct in, has f answer it, and copies it back.
func with[T any](arg uint64, u devfs.Caller, back bool, f func(*T) error) error {
	q := new(T)
	b := unsafe.Slice((*byte)(unsafe.Pointer(q)), unsafe.Sizeof(*q))
	if err := u.In(arg, b); err != nil {
		return err
	}
	if err := f(q); err != nil {
		return err
	}
	if !back {
		return nil
	}
	return u.Out(arg, b)
}

func (s *SyncFile) IoctlFor(req, arg uint64, u devfs.Caller) (int64, error) {
	switch req {
	case ioSyncMerge:
		return 0, with(arg, u, true, func(q *SyncMergeData) (err error) {
			if q.Flags != 0 || q.Pad != 0 {
				return syscall.EINVAL
			}
			other, err := fencesOf(q.Fd2, u)
			if err != nil {
				return syscall.ENOENT
			}
			m := NewSyncFile(text(q.Name[:]), merged(append(append([]*Fence(nil), s.fences...), other...))...)
			q.Fence, err = u.Install(m, "sync_file", true, false)
			return err
		})
	case ioSyncFileInfo:
		return 0, with(arg, u, true, func(q *SyncFileInfo) error { return s.info(q, u) })
	}
	return 0, syscall.ENOTTY
}

// merged drops what a later fence of the same context stands for.
func merged(fs []*Fence) []*Fence {
	var out []*Fence
next:
	for _, f := range fs {
		for i, g := range out {
			if f == g || f.Context != 0 && f.Context == g.Context {
				if f.Seq > g.Seq {
					out[i] = f
				}
				continue next
			}
		}
		out = append(out, f)
	}
	return out
}

func (s *SyncFile) info(q *SyncFileInfo, u devfs.Caller) error {
	if q.Flags != 0 || q.Pad != 0 {
		return syscall.EINVAL
	}
	room := q.Num_fences
	setText(q.Name[:], s.Name)
	q.Num_fences, q.Status = uint32(len(s.fences)), 1
	infos := make([]SyncFenceInfo, len(s.fences))
	for i, f := range s.fences {
		st, when := f.status()
		if st < 0 || st == 0 && q.Status > 0 {
			q.Status = st
		}
		infos[i].Status, infos[i].Timestamp_ns = st, uint64(when)
		setText(infos[i].Obj_name[:], f.Timeline)
		setText(infos[i].Driver_name[:], f.Driver)
	}
	if room == 0 {
		return nil
	}
	if int(room) < len(infos) {
		return syscall.EINVAL
	}
	return outSlice(u, q.Sync_fence_info, infos)
}

// outSlice copies v to the program's array at va.
func outSlice[T any](u devfs.Caller, va uint64, v []T) error {
	if len(v) == 0 {
		return nil
	}
	return u.Out(va, unsafe.Slice((*byte)(unsafe.Pointer(&v[0])), len(v)*int(unsafe.Sizeof(v[0]))))
}

// inSlice is the program's array of n at va; more than most is refused.
func inSlice[T any](u devfs.Caller, va uint64, n, most uint32) ([]T, error) {
	if n > most {
		return nil, syscall.EINVAL
	}
	if n == 0 {
		return nil, nil
	}
	v := make([]T, n)
	return v, u.In(va, unsafe.Slice((*byte)(unsafe.Pointer(&v[0])), len(v)*int(unsafe.Sizeof(v[0]))))
}

// InSlice is that for a driver's requests.
func InSlice[T any](u devfs.Caller, va uint64, n, most uint32) ([]T, error) {
	return inSlice[T](u, va, n, most)
}

// text is a C string's.
func text(b []int8) string {
	var s []byte
	for _, c := range b {
		if c == 0 {
			break
		}
		s = append(s, byte(c))
	}
	return string(s)
}

func setText(b []int8, s string) {
	clear(b)
	for i := 0; i < len(s) && i < len(b)-1; i++ {
		b[i] = int8(s[i])
	}
}
