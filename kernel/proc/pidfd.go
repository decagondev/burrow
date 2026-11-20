package proc

// pidfd.go - pidfd_open(2) (W29-S01: CPython's asyncio watches its
// children's exit with a pidfd when the system has them). A pidfd is a
// descriptor for one process that polls readable once the process has
// exited (a zombie or reaped), so it can sit in poll, select and epoll with
// sockets; reading it is EINVAL, as on Linux. It is always close-on-exec.
// pidfd_send_signal (W29-S03) signals the process, with kill's permission
// rule (ESRCH once it has exited; no siginfo, no flags), and takes an open
// /proc/<pid> directory as Linux does. Not served:
// pidfd_getfd, waitid(P_PIDFD) and clone's CLONE_PIDFD; the process is
// still reaped with wait4 by its pid.
// Docs: POSIX_COVERAGE.md (Processes), WAVE-29-python.md.

import (
	"io/fs"
	"strconv"
	"strings"
	"syscall"
)

const pidfdNonblock = oNonblock // PIDFD_NONBLOCK is O_NONBLOCK

// pidfd is the file behind the descriptor: the process's done channel.
type pidfd struct {
	done   <-chan struct{}
	target *Process
}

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
	f := newFile(&pidfd{done: target.done, target: target}, nil)
	f.flags = oRDWR | flags&oNonblock
	n, err := p.fds.add(f, 0, true)
	if err != nil {
		f.unref()
		return ok(errno(err))
	}
	return ok(int64(n))
}

// pidfd_send_signal(pidfd, sig, info, flags).
func sysPidfdSendSignalFn(p *Process, a [6]uint64) (int64, bool) {
	f := p.fds.get(a[0])
	if f == nil {
		return ok(-int64(syscall.EBADF))
	}
	target, e := p.pidfdTarget(f)
	sig := int(int32(a[1]))
	switch {
	case e < 0:
		return ok(e)
	case a[2] != 0 || a[3] != 0 || sig < 0 || sig > nSig:
		return ok(-int64(syscall.EINVAL))
	}
	select {
	case <-target.done:
		return ok(-int64(syscall.ESRCH))
	default:
	}
	if !p.mayKill(target, sig) {
		return ok(-int64(syscall.EPERM))
	}
	if sig != 0 {
		target.send(sig, sigInfo{signo: int32(sig), code: siUser, pid: int32(p.PID), uid: p.Cred().UID[idReal]})
	}
	return ok(0)
}

// pidfdTarget is the process a pidfd names, or one a descriptor open on a
// /proc/<pid> directory names (Linux takes those too: CPython's tests
// signal themselves through one); anything else is EBADF.
func (p *Process) pidfdTarget(f *file) (*Process, int64) {
	if pf, isP := f.f.(*pidfd); isP {
		return pf.target, 0
	}
	rest, inProc := strings.CutPrefix(f.path, "proc/")
	pid, err := strconv.Atoi(rest)
	if !inProc || err != nil || pid <= 0 {
		return nil, -int64(syscall.EBADF) // not a pidfd, as Linux
	}
	p.sys.mu.Lock()
	q := p.sys.byPID[pid]
	p.sys.mu.Unlock()
	if q == nil {
		return nil, -int64(syscall.ESRCH)
	}
	return q, 0
}

func init() {
	table[434] = sysPidfdOpenFn
	table[424] = sysPidfdSendSignalFn
}
