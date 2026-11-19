package proc

// sigwait.go - waiting for signals without handlers (W29-S01: CPython's
// census; signal.sigpending, sigwait, sigtimedwait and sigwaitinfo).
// rt_sigpending reports the signals pending on the thread or its process
// that it blocks. rt_sigtimedwait takes the lowest pending signal of a set
// (the thread's own first) and returns its number and siginfo instead of
// running a handler; while it waits, the set is the thread's waitSet, so
// send wakes it for those signals although it blocks them. A signal it
// does not block and that is not in the set ends the wait with EINTR, as
// on Linux. It never changes the signal mask. Docs: POSIX_COVERAGE.md
// (Signals), WAVE-29-python.md.

import (
	"encoding/binary"
	"syscall"
	"time"
)

const (
	sigsetBytes        = 8   // the kernel's sigset_t: 64 signals
	maxTimespecSeconds = 9e9 // a longer timespec is cut to this, inside time.Duration
)

// rt_sigpending(set, sigsetsize).
func sysRtSigpendingFn(t *Thread, a [6]uint64) (int64, bool) {
	if a[1] > sigsetBytes {
		return ok(-int64(syscall.EINVAL))
	}
	p := t.p
	p.mu.Lock()
	set := (t.pending | p.pending) & t.sigMask
	p.mu.Unlock()
	var b [sigsetBytes]byte
	binary.LittleEndian.PutUint64(b[:], set)
	return ok(errno(p.mem.CopyOut(a[0], b[:a[1]])))
}

// rt_sigtimedwait(set, info, timeout, sigsetsize): the signal's number, or
// EAGAIN when timeout (NULL: none) passes first.
func sysRtSigtimedwaitFn(t *Thread, a [6]uint64) (int64, bool) {
	p := t.p
	if a[3] != sigsetBytes {
		return ok(-int64(syscall.EINVAL))
	}
	var b [sigsetBytes]byte
	if err := p.mem.CopyIn(a[0], b[:]); err != nil {
		return ok(errno(err))
	}
	set := binary.LittleEndian.Uint64(b[:]) &^ unblockable
	var deadline <-chan time.Time
	if a[2] != 0 {
		d, e := p.readTimespec(a[2])
		if e < 0 {
			return ok(e)
		}
		tm := time.NewTimer(d)
		defer tm.Stop()
		deadline = tm.C
	}
	for {
		sig, info, wake, e := t.takeWaited(set)
		if sig != 0 {
			if a[1] != 0 {
				var si [128]byte
				putSiginfo(si[:], info)
				if err := p.mem.CopyOut(a[1], si[:]); err != nil {
					return ok(errno(err))
				}
			}
			return ok(int64(sig))
		}
		if e < 0 {
			return ok(e)
		}
		select {
		case <-wake:
		case <-deadline:
			p.mu.Lock()
			t.waitSet = 0
			p.mu.Unlock()
			return ok(-int64(syscall.EAGAIN))
		}
	}
}

// takeWaited removes the lowest pending signal in set and returns it with
// its siginfo; else, with nothing deliverable outside the set, it leaves
// set as t's waitSet and returns the channel that closes when a signal
// arrives (EINTR when a signal t takes is already pending).
func (t *Thread) takeWaited(set uint64) (int, sigInfo, <-chan struct{}, int64) {
	p := t.p
	p.mu.Lock()
	defer p.mu.Unlock()
	if ready := (t.pending | p.pending) & set; ready != 0 {
		sig := 1
		for ready&bit(sig) == 0 {
			sig++
		}
		info := p.info[sig]
		if t.pending&bit(sig) != 0 {
			t.pending &^= bit(sig)
			info = t.info[sig]
		} else {
			p.pending &^= bit(sig)
		}
		t.waitSet = 0
		return sig, info, nil, 0
	}
	if t.deliverableLocked() {
		t.waitSet = 0
		return 0, sigInfo{}, nil, -int64(syscall.EINTR)
	}
	select { // nothing pending for t: a closed channel from before is stale
	case <-t.sigWake:
		t.sigWake = make(chan struct{})
	default:
	}
	t.waitSet = set
	return 0, sigInfo{}, t.sigWake, 0
}

// readTimespec reads a struct timespec at va as a duration (EINVAL when
// it is negative or its nanoseconds are out of range).
func (p *Process) readTimespec(va uint64) (time.Duration, int64) {
	var ts [16]byte
	if err := p.mem.CopyIn(va, ts[:]); err != nil {
		return 0, errno(err)
	}
	sec, nsec := int64(binary.LittleEndian.Uint64(ts[0:])), int64(binary.LittleEndian.Uint64(ts[8:]))
	if sec < 0 || nsec < 0 || nsec >= 1e9 {
		return 0, -int64(syscall.EINVAL)
	}
	if sec >= maxTimespecSeconds { // about 285 years: as good as forever
		sec = maxTimespecSeconds
	}
	return time.Duration(sec)*time.Second + time.Duration(nsec), 0
}

func init() {
	ttable[127] = sysRtSigpendingFn
	ttable[128] = sysRtSigtimedwaitFn
}
