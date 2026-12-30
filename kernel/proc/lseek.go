package proc

// lseek.go - lseek(2), with SEEK_DATA and SEEK_HOLE (BUG-0322). Never
// answers for a pipe or a socket: they have no place (ESPIPE).
// Docs: docs/man/man2/lseek.2, POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"io"
	"io/fs"
	"syscall"
)

func sysLseekFn(p *Process, a [6]uint64) (int64, bool) {
	f := p.fds.get(a[0])
	if f == nil {
		return ok(-int64(syscall.EBADF))
	}
	if _, isDir := f.f.(fs.ReadDirFile); isDir {
		return ok(seekDir(f, int64(a[1]), int(a[2])))
	}
	s, isSeeker := f.f.(io.Seeker)
	if !isSeeker {
		s, isSeeker = device(f).(io.Seeker) // a device that seeks (/dev/null)
	}
	if !isSeeker {
		return ok(-int64(syscall.ESPIPE))
	}
	off, whence := int64(a[1]), int(int32(a[2]))
	if whence < 0 || whence > seekHole || whence == io.SeekStart && off < 0 { // BUG-0322
		return ok(-int64(syscall.EINVAL))
	}
	if whence >= seekData {
		if off, whence = p.seekDataHole(f, off, whence); off < 0 {
			return ok(off)
		}
	}
	off, err := s.Seek(off, whence)
	if err != nil {
		return ok(-int64(syscall.EINVAL)) // before the start, whatever the file system calls it
	}
	return ok(off)
}

const (
	seekData = 3 // lseek's SEEK_DATA and SEEK_HOLE
	seekHole = 4
)

// seekDataHole is where SEEK_DATA or SEEK_HOLE from off leads in f: a
// position from the start, or -errno. Every regular file is one stretch of
// data with the hole at its end, the answer Linux gives for a file system
// that does not tell.
func (p *Process) seekDataHole(f *file, off int64, whence int) (int64, int) {
	st, e := p.fileStat(f)
	if e < 0 {
		return e, 0
	}
	size := int64(binary.LittleEndian.Uint64(st[48:]))
	switch {
	case binary.LittleEndian.Uint32(st[24:])&syscall.S_IFMT != syscall.S_IFREG:
		return -int64(syscall.EINVAL), 0
	case off < 0 || off >= size:
		return -int64(syscall.ENXIO), 0
	case whence == seekHole:
		return size, io.SeekStart
	}
	return off, io.SeekStart
}
