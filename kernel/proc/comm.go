package proc

// comm.go - thread names (W29-S03): each thread has a name of at most 15
// bytes, its program's base name until it is given one, as Linux's comm.
// prctl's PR_SET_NAME and PR_GET_NAME set and read the caller's; writing
// /proc/<pid>/task/<tid>/comm (musl's pthread_setname_np) or
// /proc/<pid>/comm (the main thread's) sets another's of the same process,
// or any process's for root; reading them, and ps, shows them. execve gives
// the main thread the new program's name. Until W29 the names were ignored
// (CPython's threading test_change_name). Docs: POSIX_COVERAGE.md.

import (
	"errors"
	"io/fs"
	"strconv"
	"strings"
	"syscall"
)

// nameLocked is t's name (p.mu held).
func (t *Thread) nameLocked() string {
	if t.name != "" {
		return t.name
	}
	return comm(t.p.Path)
}

// setName gives t the name in b (cut at a NUL or newline, then to 15 bytes).
func (t *Thread) setName(b []byte) {
	name := string(b)
	if i := strings.IndexAny(name, "\x00\n"); i >= 0 {
		name = name[:i]
	}
	if len(name) > commMax {
		name = name[:commMax]
	}
	t.p.mu.Lock()
	t.name = name
	t.p.mu.Unlock()
}

// prctl(option, ...): the thread name, dumpable, timer slack, the parent's death signal
// (pdeath.go), the capability options
// (capprctl.go) and seccomp's (seccomp.go); anything else EINVAL.
func sysPrctlFn(t *Thread, a [6]uint64) (int64, bool) {
	p := t.p
	switch a[0] {
	case prSetName:
		name, err := p.mem.CString(a[1], commMax+1) // to its NUL, not past it (BUG-0318)
		b := []byte(name)
		if errors.Is(err, syscall.ENAMETOOLONG) {
			b = make([]byte, commMax)
			err = p.mem.CopyIn(a[1], b)
		}
		if err != nil {
			return ok(errno(err))
		}
		t.setName(b)
		return ok(0)
	case prGetDumpable, prSetDumpable: // W35-S02 (ptrace.go)
		return ok(p.dumpable(a[0] == prSetDumpable, a[1]))
	case prGetName:
		name := make([]byte, commMax+1) // TASK_COMM_LEN, NUL-padded
		p.mu.Lock()
		copy(name[:commMax], t.nameLocked())
		p.mu.Unlock()
		return ok(errno(p.mem.CopyOut(a[1], name)))
	}
	if res, handled := t.slackPrctl(a); handled { // W45-S03 (timerslack.go)
		return ok(res)
	}
	if res, handled := p.subreaperPrctl(a); handled { // W41-S05 (subreaper.go)
		return ok(res)
	}
	if res, handled := p.pdeathPrctl(a); handled { // W38-S06 (pdeath.go)
		return ok(res)
	}
	if res, handled := p.capPrctl(a); handled { // W38-S01 (capprctl.go)
		return ok(res)
	}
	if res, handled := t.secPrctl(a); handled { // W38-S02 (seccomp.go)
		return ok(res)
	}
	return ok(-int64(syscall.EINVAL))
}

// commTarget is the thread a writable comm path names: proc/<pid>/comm
// (its main thread) or proc/<pid>/task/<tid>/comm; nil if name is not one.
func (p *Process) commTarget(name string) (*Thread, bool) {
	parts := p.procParts(name) // BUG-0229: wherever its /proc is mounted
	if len(parts) < 3 || parts[0] != "proc" || parts[len(parts)-1] != "comm" {
		return nil, false
	}
	pid, err := strconv.Atoi(parts[1])
	if err != nil {
		return nil, false
	}
	tid := pid
	switch {
	case len(parts) == 5 && parts[2] == "task":
		if tid, err = strconv.Atoi(parts[3]); err != nil {
			return nil, false
		}
	case len(parts) != 3:
		return nil, false
	}
	s := p.sys
	s.mu.Lock()
	q := s.byPID[p.procPID(name, pid)] // W39-S03: as the mount numbers it
	s.mu.Unlock()
	if q == nil {
		return nil, true
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.threads[p.procPID(name, tid)], true
}

// openComm opens a comm file for writing: a file whose writes name the
// thread (EACCES for another user's process, ENOENT for a gone thread).
func (p *Process) openComm(name string) (fs.File, int64, bool) {
	t, isComm := p.commTarget(name)
	switch {
	case !isComm:
		return nil, 0, false
	case t == nil:
		return nil, -int64(syscall.ENOENT), true
	}
	if q, me := t.p.Cred(), p.Cred(); t.p != p && !me.capable(capSysPtrace) && me.UID[1] != q.UID[0] {
		return nil, -int64(syscall.EACCES), true
	}
	return &commFile{t: t}, 0, true
}

// commFile is an open comm file: each write names its thread.
type commFile struct{ t *Thread }

func (c *commFile) Write(b []byte) (int, error) { c.t.setName(b); return len(b), nil }
func (c *commFile) Read([]byte) (int, error)    { return 0, syscall.EBADF }
func (c *commFile) Close() error                { return nil }
func (c *commFile) Stat() (fs.FileInfo, error)  { return anonInfo("comm"), nil }

func init() { ttable[sysPrctl] = sysPrctlFn }

// dumpable is prctl's PR_GET_DUMPABLE and PR_SET_DUMPABLE (0 or 1).
func (p *Process) dumpable(set bool, v uint64) int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !set {
		if p.undumpable {
			return 0
		}
		return 1
	}
	if v > 1 {
		return -int64(syscall.EINVAL)
	}
	p.undumpable = v == 0
	return 0
}
