package proc

// pidfd.go - pidfd_open(2) (W29-S01: CPython's asyncio watches its
// children's exit with a pidfd when the system has them). A pidfd is a
// descriptor for one process that polls readable once the process has
// exited (a zombie or reaped), so it can sit in poll, select and epoll with
// sockets; reading it is EINVAL, as on Linux. It is always close-on-exec.
// Not served: pidfd_send_signal, pidfd_getfd, waitid(P_PIDFD) and clone's
// CLONE_PIDFD; the process is still reaped with wait4 by its pid.
// Docs: POSIX_COVERAGE.md (Processes), WAVE-29-python.md.

import (
	"io/fs"
	"syscall"
)

const pidfdNonblock = oNonblock // PIDFD_NONBLOCK is O_NONBLOCK

// pidfd is the file behind the descriptor: the process's done channel.
type pidfd struct{ done <-chan struct{} }

func (f *pidfd) Read([]byte) (int, error)   { return 0, syscall.EINVAL }
func (f *pidfd) Write([]byte) (int, error)  { return 0, syscall.EINVAL }
func (f *pidfd) Close() error               { return nil }
func (f *pidfd) Stat() (fs.FileInfo, error) { return anonInfo("[pidfd]"), nil }

// Poll: readable (POLLIN) once the process has exited.
func (f *pidfd) Poll() (int16, <-chan struct{}) {
	select {
	case <-f.done:
		return pollIn, nil
	default:
		return 0, f.done
	}
}

// pidfd_open(pid, flags).
func sysPidfdOpenFn(p *Process, a [6]uint64) (int64, bool) {
	pid, flags := int64(int32(a[0])), int(a[1])
	if pid <= 0 || flags&^pidfdNonblock != 0 {
		return ok(-int64(syscall.EINVAL))
	}
	s := p.sys
	s.mu.Lock()
	target := s.byPID[int(pid)]
	s.mu.Unlock()
	if target == nil {
		return ok(-int64(syscall.ESRCH))
	}
	f := newFile(&pidfd{done: target.done}, nil)
	f.flags = oRDWR | flags&oNonblock
	n, err := p.fds.add(f, 0, true)
	if err != nil {
		f.unref()
		return ok(errno(err))
	}
	return ok(int64(n))
}

func init() { table[434] = sysPidfdOpenFn }
