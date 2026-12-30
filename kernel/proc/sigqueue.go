package proc

// sigqueue.go - rt_sigqueueinfo(2) and rt_tgsigqueueinfo(2) (W58-S08): a
// signal with a value, for a process or for one thread, which sigqueue(3)
// and pthread_sigqueue(3) send. The siginfo is the caller's: its si_code,
// its si_pid and si_uid as written, its si_value. As on Linux a code that
// only the kernel and kill give (0 and above, SI_TKILL) may be sent to the
// caller's own process alone, so that nobody is told a lie about a sender.
// Never sends to a group. Docs: docs/man/man2/sigqueue.2, POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"syscall"
)

// queuedInfo reads the siginfo at va for signal sig.
func (p *Process) queuedInfo(va uint64, sig int) (sigInfo, int64) {
	var b [siginfoSize]byte
	if err := p.mem.CopyIn(va, b[:]); err != nil {
		return sigInfo{}, errno(err)
	}
	le := binary.LittleEndian
	return sigInfo{signo: int32(sig), errno: int32(le.Uint32(b[4:])), code: int32(le.Uint32(b[8:])),
		pid: int32(le.Uint32(b[16:])), uid: le.Uint32(b[20:]), value: le.Uint64(b[24:]), queued: true}, 0
}

// rt_sigqueueinfo(pid, sig, info).
func sysSigqueueFn(p *Process, a [6]uint64) (int64, bool) {
	pid, sig := int(int32(a[0])), int(int32(a[1]))
	info, e := p.queuedInfo(a[2], sig)
	if e < 0 {
		return ok(e)
	}
	if (info.code >= 0 || info.code == siTkill) && pid != p.out(p.PID) {
		return ok(-int64(syscall.EPERM))
	}
	if sig < 0 || sig > nSig {
		return ok(-int64(syscall.EINVAL))
	}
	var target *Process
	if pid > 0 {
		p.sys.mu.Lock()
		target = p.lookPID(pid)
		p.sys.mu.Unlock()
	}
	switch {
	case target == nil:
		return ok(-int64(syscall.ESRCH))
	case !p.mayKill(target, sig):
		return ok(-int64(syscall.EPERM))
	}
	if sig != 0 && !target.initIgnores(p, sig) {
		target.send(sig, info)
	}
	return ok(0)
}

// rt_tgsigqueueinfo(tgid, tid, sig, info).
func sysTgsigqueueFn(t *Thread, a [6]uint64) (int64, bool) {
	p := t.p
	tgid, tid, sig := int(int32(a[0])), int(int32(a[1])), int(int32(a[2]))
	info, e := p.queuedInfo(a[3], sig)
	if e < 0 {
		return ok(e)
	}
	switch {
	case tgid <= 0 || tid <= 0:
		return ok(-int64(syscall.EINVAL))
	case (info.code >= 0 || info.code == siTkill) && tgid != p.out(p.PID):
		return ok(-int64(syscall.EPERM))
	case sig < 0 || sig > nSig:
		return ok(-int64(syscall.EINVAL))
	}
	g, n := p.in(tgid), p.in(tid)
	if g == 0 || n == 0 {
		return ok(-int64(syscall.ESRCH))
	}
	target := p.sys.thread(int64(g), n)
	switch {
	case target == nil:
		return ok(-int64(syscall.ESRCH))
	case !p.mayKill(target.p, sig):
		return ok(-int64(syscall.EPERM))
	}
	if sig != 0 && !target.p.initIgnores(p, sig) {
		target.send(sig, info)
	}
	return ok(0)
}

func init() {
	table[129] = sysSigqueueFn
	ttable[297] = sysTgsigqueueFn
}
