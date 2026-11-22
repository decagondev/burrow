package proc

// sigtemp.go - the temporary signal mask of pselect6, ppoll and epoll_pwait
// (BUG-0069): the mask a call names is the thread's while it waits, as
// rt_sigsuspend's, so a signal it unblocks ends the wait with EINTR and its
// handler runs; the mask before the call comes back when the call returns
// (finish), or in the handler's frame. GNU make's jobserver waits for
// SIGCHLD this way. Never changes SIGKILL or SIGSTOP.
// Docs: POSIX_COVERAGE.md (Signals); BUGS_AND_MITIGATIONS.md BUG-0069.

import (
	"encoding/binary"
	"syscall"
)

// tempMask makes the sigset_t at va (size bytes; 0 is no mask) t's mask
// until the call returns; a signal it leaves deliverable wakes the wait.
func (t *Thread) tempMask(va, size uint64) int64 {
	if va == 0 {
		return 0
	}
	if size != 8 {
		return -int64(syscall.EINVAL)
	}
	p := t.p
	var b [8]byte
	if err := p.mem.CopyIn(va, b[:]); err != nil {
		return errno(err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !t.suspended {
		t.suspendMask, t.suspended = t.sigMask, true // finish puts it back
	}
	t.sigMask = binary.LittleEndian.Uint64(b[:]) &^ unblockable
	if t.deliverableLocked() {
		t.wakeLocked()
	}
	return 0
}

// pselectMask reads pselect6's sixth argument, {const sigset_t *, size_t},
// and applies the mask it names.
func (t *Thread) pselectMask(va uint64) int64 {
	if va == 0 {
		return 0
	}
	var b [16]byte
	if err := t.p.mem.CopyIn(va, b[:]); err != nil {
		return errno(err)
	}
	return t.tempMask(binary.LittleEndian.Uint64(b[0:]), binary.LittleEndian.Uint64(b[8:]))
}
