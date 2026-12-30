package proc

// pidfd.go - pidfd_open(2) (W29-S01: CPython's asyncio watches its
// children's exit with a pidfd when the system has them). A pidfd is a
// descriptor for one process that polls readable once the process has
// exited (a zombie or reaped), so it can sit in poll, select and epoll with
// sockets; reading it is EINVAL, as on Linux. It is always close-on-exec.
// pidfd_send_signal (W29-S03) signals the process, with kill's permission
// rule (ESRCH once it has been waited for; no siginfo, no flags), and takes an open
// /proc/<pid> directory as Linux does. Not served:
// pidfd_getfd. waitid(P_PIDFD) waits for the process it names, and a fork
// with CLONE_PIDFD gives the parent one (BUG-0116, waitid.go, clone.go).
// Docs: POSIX_COVERAGE.md (Processes), WAVE-29-python.md.

import (
	"encoding/binary"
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
	target := p.lookPID(int(pid)) // W39-S03: the caller's number
	s.mu.Unlock()
	if target == nil {
		return ok(-int64(syscall.ESRCH))
	}
	return ok(p.addPidfd(target, flags&oNonblock))
}

// addPidfd gives p a close-on-exec pidfd for target: its number, or an
// error.
func (p *Process) addPidfd(target *Process, nonblock int) int64 {
	f := newFile(&pidfd{done: target.done, target: target}, nil)
	f.flags = oRDWR | nonblock
	n, err := p.fds.add(f, 0, true)
	if err != nil {
		f.unref()
		return errno(err)
	}
	return int64(n)
}

// forkPidfd is clone's CLONE_PIDFD (BUG-0116): a pidfd for the child pid,
// added after the fork copied the descriptors (the child has none), its
// number written at va. The child's pid, or the error; a child that cannot
// have its pidfd still runs, a plain child.
func (p *Process) forkPidfd(pid int, va uint64) int64 {
	p.sys.mu.Lock()
	c := p.sys.byPID[pid]
	p.sys.mu.Unlock()
	if c == nil { // reaped already: cannot happen before the parent's answer
		return -int64(syscall.ESRCH)
	}
	n := p.addPidfd(c, 0)
	if n < 0 {
		return n
	}
	var word [4]byte
	binary.LittleEndian.PutUint32(word[:], uint32(n))
	if err := p.mem.CopyOut(va, word[:]); err != nil {
		return errno(err)
	}
	return int64(pid)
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
	p.sys.mu.Lock()
	there := p.sys.byPID[target.PID] == target // until it is waited for, as Linux says (BUG-0319)
	p.sys.mu.Unlock()
	if !there {
		return ok(-int64(syscall.ESRCH))
	}
	if !p.mayKill(target, sig) {
		return ok(-int64(syscall.EPERM))
	}
	if sig != 0 && !target.initIgnores(p, sig) { // BUG-0319: kill's rule, and the receiver's number
		target.send(sig, sigInfo{signo: int32(sig), code: siUser, pid: int32(target.out(p.PID)), uid: p.Cred().UID[idReal]})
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
	rest, inProc := strings.CutPrefix(f.getPath(), "proc/")
	pid, err := strconv.Atoi(rest)
	if !inProc || err != nil || pid <= 0 {
		return nil, -int64(syscall.EBADF) // not a pidfd, as Linux
	}
	p.sys.mu.Lock()
	q := p.sys.byPID[p.procPID(f.getPath(), pid)] // W39-S03: as the mount numbers it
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
