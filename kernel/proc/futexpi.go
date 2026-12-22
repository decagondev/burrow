package proc

// futexpi.go - futex's priority-inheritance operations (W53-S06, BUG-0261):
// FUTEX_LOCK_PI, LOCK_PI2, UNLOCK_PI and TRYLOCK_PI, the kernel's half of
// a PI mutex. The word holds the owner's TID (low 30 bits) and
// FUTEX_WAITERS; user space takes a free word and frees an uncontended one
// with a compare-and-swap of its own, and calls the kernel otherwise.
// musl asks LOCK_PI once to see whether PTHREAD_PRIO_INHERIT works, and
// PulseAudio's mutexes abort unless it does. Every change to the word is
// an atomic compare-and-swap in the frame (robustexit.go's cas32), under futexMu, so
// it never loses a race with the user's own. Burrow schedules no
// priorities, so nothing is inherited: the operations give Linux's
// ownership hand-off (the unlock gives the lock to the first waiter) and
// its errors. A thread that dies holding a lock on its robust list
// (robustexit.go) hands it to the first waiter with FUTEX_OWNER_DIED, so
// musl's lock says EOWNERDEAD; a lock whose owner is gone without that is
// ESRCH to a new locker, as on Linux.
// TIDs in the word are the caller's pid namespace's, as gettid gives them
// and robustexit.go writes them (podman's containers have their own).
// Never blocks with futexMu held. Docs: WAVE-53-alpine-programs.md (S06).

import (
	"encoding/binary"
	"syscall"
	"time"
)

const (
	futexLockPI    = 6
	futexUnlockPI  = 7
	futexTrylockPI = 8
	futexLockPI2   = 13 // the word's bits are robustexit.go's
)

// piWaiter is a thread asleep in LOCK_PI; the unlock that hands it the lock
// closes got after writing its TID into the word.
type piWaiter struct {
	got chan struct{}
	tid uint32
}

// alive: the thread p's pid namespace calls tid exists.
func (p *Process) alive(tid uint32) bool {
	g := p.in(int(tid))
	return g != 0 && p.sys.threadOf(g) != nil
}

func (m *Mem) loadUser32(va uint64) (uint32, error) {
	var b [4]byte
	err := m.CopyIn(va, b[:])
	return binary.LittleEndian.Uint32(b[:]), err
}

// futexPI answers the PI operations of sysFutexFn.
func futexPI(t *Thread, op uint64, a [6]uint64, private bool) int64 {
	p := t.p
	switch op {
	case futexUnlockPI:
		return p.sys.futexUnlockPI(t, a[0], private)
	case futexTrylockPI:
		res, _ := p.sys.futexTakePI(t, a[0], private, false)
		return res
	}
	clock := uint64(clockRealtime) // LOCK_PI's timeout is on CLOCK_REALTIME
	if op == futexLockPI2 && a[1]&futexClockRealtime == 0 {
		clock = clockMonotonic
	}
	timeout, e := futexTimeout(p, a[3], true, clock)
	if e != 0 {
		return e
	}
	return t.futexLockPI(a[0], timeout, private)
}

// futexTakePI tries to take the lock at va for t (futexMu taken here). With
// queue, a held lock gets FUTEX_WAITERS and a waiter for t, returned to
// sleep on; without, a held lock is EAGAIN.
func (s *System) futexTakePI(t *Thread, va uint64, private bool, queue bool) (int64, *piWaiter) {
	m, me := t.p.mem, uint32(t.p.out(t.TID)) // as musl's gettid says it
	s.futexMu.Lock()
	defer s.futexMu.Unlock()
	key := keyOf(m, va, private)
	for {
		v, err := m.loadUser32(va)
		if err != nil {
			return errno(err), nil
		}
		owner := v & futexTIDMask
		switch {
		case owner == me:
			return -int64(syscall.EDEADLK), nil
		case owner == 0 || (v&futexOwnerDied != 0 && !t.p.alive(owner)):
			nv := me | v&futexOwnerDied
			if len(s.futexPIs[key]) > 0 {
				nv |= futexWaiters
			}
			if swapped, err := m.cas32(va, v, nv); err != nil {
				return errno(err), nil
			} else if swapped {
				return 0, nil
			}
			continue // the user changed it: look again
		case !queue:
			return -int64(syscall.EAGAIN), nil
		case !t.p.alive(owner):
			return -int64(syscall.ESRCH), nil
		}
		if v&futexWaiters == 0 {
			if swapped, err := m.cas32(va, v, v|futexWaiters); err != nil {
				return errno(err), nil
			} else if !swapped {
				continue
			}
		}
		w := &piWaiter{got: make(chan struct{}), tid: me}
		s.futexPIs[key] = append(s.futexPIs[key], w)
		return 0, w
	}
}

// futexLockPI takes the lock at va, sleeping until an unlock hands it over,
// the timeout passes (ETIMEDOUT) or a signal comes (EINTR, which the
// dispatcher restarts unless a handler says not).
func (t *Thread) futexLockPI(va uint64, timeout time.Duration, private bool) int64 {
	s := t.p.sys
	res, w := s.futexTakePI(t, va, private, true)
	if w == nil {
		return res
	}
	var expire <-chan time.Time
	if timeout >= 0 {
		tm := time.NewTimer(timeout)
		defer tm.Stop()
		expire = tm.C
	}
	select {
	case <-w.got:
		return 0
	case <-expire:
		res = -int64(syscall.ETIMEDOUT)
	case <-t.cancel():
		res = -int64(syscall.EINTR)
	}
	s.futexMu.Lock()
	defer s.futexMu.Unlock()
	select {
	case <-w.got: // handed the lock while giving up: it is ours
		return 0
	default:
	}
	s.futexRemovePI(w)
	return res
}

// futexUnlockPI frees t's lock at va: to the first waiter, whose TID goes
// into the word (with FUTEX_WAITERS while others wait), or to nobody.
func (s *System) futexUnlockPI(t *Thread, va uint64, private bool) int64 {
	m, me := t.p.mem, uint32(t.p.out(t.TID)) // as musl's gettid says it
	s.futexMu.Lock()
	defer s.futexMu.Unlock()
	key := keyOf(m, va, private)
	for {
		v, err := m.loadUser32(va)
		if err != nil {
			return errno(err)
		}
		if v&futexTIDMask != me {
			return -int64(syscall.EPERM)
		}
		swapped, err := s.futexHandPI(m, va, key, v, 0)
		if err != nil {
			return errno(err)
		}
		if swapped {
			return 0
		}
	}
}

// futexHandPI swaps the word at va from v to the first waiter's TID, with
// flags and with FUTEX_WAITERS while others wait, and wakes it; with no
// waiter, to flags alone (futexMu held).
func (s *System) futexHandPI(m *Mem, va uint64, key futexKey, v, flags uint32) (bool, error) {
	q := s.futexPIs[key]
	nv := flags
	if len(q) > 0 {
		nv |= q[0].tid
		if len(q) > 1 {
			nv |= futexWaiters
		}
	}
	swapped, err := m.cas32(va, v, nv)
	if err != nil || !swapped {
		return swapped, err
	}
	if len(q) > 0 {
		close(q[0].got)
		if len(q) == 1 {
			delete(s.futexPIs, key)
		} else {
			s.futexPIs[key] = q[1:]
		}
	}
	return true, nil
}

// futexPIOwnerDied gives a dead owner's PI lock at va, which
// robustexit.go marked FUTEX_OWNER_DIED, to its first waiter.
func (s *System) futexPIOwnerDied(m *Mem, va uint64) {
	s.futexMu.Lock()
	defer s.futexMu.Unlock()
	key := keyOf(m, va, false)
	if len(s.futexPIs[key]) == 0 {
		key = keyOf(m, va, true)
	}
	for tries := 0; tries < 16; tries++ {
		v, err := m.loadUser32(va)
		if err != nil || v&futexTIDMask != 0 {
			return
		}
		if swapped, err := s.futexHandPI(m, va, key, v, futexOwnerDied); err != nil || swapped {
			return
		}
	}
}

// futexRemovePI takes w out of whatever PI queue holds it (futexMu held).
func (s *System) futexRemovePI(w *piWaiter) {
	for k, q := range s.futexPIs {
		for i, o := range q {
			if o == w {
				s.futexPIs[k] = append(q[:i:i], q[i+1:]...)
				if len(s.futexPIs[k]) == 0 {
					delete(s.futexPIs, k)
				}
				return
			}
		}
	}
}
