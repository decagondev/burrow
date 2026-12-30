package proc

// futex.go - futex(2) for user programs (W12-S01). A waiter is a channel,
// queued under (address space, address); checking the word and queueing
// happen under one lock, as do waking and requeueing, so no wake-up can
// fall between a waiter's check and its sleep. A futex is private to an
// address space, unless its word is on a page shared between address
// spaces (MAP_SHARED, /dev/shm, memfd, SysV segments, device memory) and
// the caller did not say FUTEX_PRIVATE_FLAG: then it is keyed by the frame,
// so a process-shared semaphore's post in one process wakes its wait in
// another, as on Linux (W29-S02: multiprocessing's locks). Never blocks
// with futexMu held. Docs: WAVE-12-ports.md, WAVE-29-python.md.

import (
	"encoding/binary"
	"syscall"
	"time"
)

const (
	futexWait          = 0
	futexWake          = 1
	futexRequeue       = 3
	futexCmpRequeue    = 4
	futexWaitBitset    = 9
	futexWakeBitset    = 10
	futexPrivate       = 128
	futexClockRealtime = 256
	futexCmdMask       = ^uint64(futexPrivate | futexClockRealtime)
)

// futexKey is a queue: (mem, va), or (nil, the word's physical address)
// for a shared page.
type futexKey struct {
	mem *Mem
	va  uint64
}

// keyOf is the queue of the word at va. Shared pages are keyed by frame
// unless private.
func keyOf(m *Mem, va uint64, private bool) futexKey {
	if !private {
		m.mu.Lock()
		pg, present := m.pages[va&^(PageSize-1)]
		m.mu.Unlock()
		if !present { // BUG-0319: touch it, as Linux does: another process may wait there
			var b [4]byte
			if m.CopyIn(va, b[:]) == nil {
				m.mu.Lock()
				pg, present = m.pages[va&^(PageSize-1)]
				m.mu.Unlock()
			}
		}
		if present && (pg.shm != nil || pg.device) {
			return futexKey{nil, pg.pa + va%PageSize}
		}
	}
	return futexKey{m, va}
}

type futexWaiter struct {
	woken  chan struct{} // closed by the waker, who also dequeues it
	bitset uint32
}

// futex(uaddr, op, val, timeout | val2, uaddr2, val3)
func sysFutexFn(t *Thread, a [6]uint64) (int64, bool) {
	p := t.p
	uaddr, op, val := a[0], a[1]&futexCmdMask, uint32(a[2])
	private := a[1]&futexPrivate != 0
	if uaddr%4 != 0 {
		return ok(-int64(syscall.EINVAL))
	}
	if private {
		t.offerFutexes() // W55-S03: the next that waits for nothing need not come here
	}
	switch op {
	case futexWait, futexWaitBitset:
		bitset := ^uint32(0)
		if op == futexWaitBitset {
			bitset = uint32(a[5])
		}
		if bitset == 0 {
			return ok(-int64(syscall.EINVAL))
		}
		clock := uint64(clockMonotonic)
		if a[1]&futexClockRealtime != 0 {
			clock = clockRealtime
		}
		timeout, e := futexTimeout(p, a[3], op == futexWaitBitset, clock)
		if e != 0 {
			return ok(e)
		}
		timeout = t.timeLeft(sysFutex, a, timeout)
		return ok(t.futexWait(uaddr, val, bitset, timeout, private))
	case futexWake, futexWakeBitset:
		bitset := ^uint32(0)
		if op == futexWakeBitset {
			bitset = uint32(a[5])
		}
		if bitset == 0 {
			return ok(-int64(syscall.EINVAL)) // as Linux (W55-S03)
		}
		return ok(int64(p.sys.futexWake(p.mem, uaddr, int(val), bitset, private)))
	case futexRequeue, futexCmpRequeue:
		if int32(a[2]) < 0 || int32(a[3]) < 0 { // BUG-0317: -1 of them took the kernel down
			return ok(-int64(syscall.EINVAL))
		}
		return ok(p.sys.futexRequeue(p.mem, uaddr, a[4], int(val), int(int32(a[3])), op == futexCmpRequeue, uint32(a[5]), private))
	case futexLockPI, futexLockPI2, futexUnlockPI, futexTrylockPI: // futexpi.go (BUG-0261)
		return ok(futexPI(t, op, a, private))
	}
	return ok(-int64(syscall.ENOSYS))
}

// futexTimeout reads the timespec at va: relative for FUTEX_WAIT, an
// absolute time on clock for FUTEX_WAIT_BITSET. -1: none.
func futexTimeout(p *Process, va uint64, absolute bool, clock uint64) (time.Duration, int64) {
	if va == 0 {
		return -1, 0
	}
	var ts [16]byte
	if err := p.mem.CopyIn(va, ts[:]); err != nil {
		return 0, errno(err)
	}
	sec, nsec := int64(binary.LittleEndian.Uint64(ts[0:])), int64(binary.LittleEndian.Uint64(ts[8:]))
	if sec < 0 || nsec < 0 || nsec >= 1e9 {
		return 0, -int64(syscall.EINVAL)
	}
	d := span(sec, nsec, 1)
	if absolute {
		d -= clockNow(clock)
	}
	return max(d, 0), 0
}

// futexWait sleeps while the word at uaddr holds val (EAGAIN otherwise)
// until a wake (0), the timeout (ETIMEDOUT) or a signal (EINTR).
func (t *Thread) futexWait(uaddr uint64, val, bitset uint32, timeout time.Duration, private bool) int64 {
	p, s := t.p, t.p.sys
	w := &futexWaiter{woken: make(chan struct{}), bitset: bitset}
	var word [4]byte
	s.futexMu.Lock()
	mine := futexKey{p.mem, uaddr}
	countFutex(mine, 1) // before the word is read (quickfutex.go)
	if err := p.mem.CopyIn(uaddr, word[:]); err != nil {
		countFutex(mine, -1)
		s.futexMu.Unlock()
		return errno(err)
	}
	if binary.LittleEndian.Uint32(word[:]) != val {
		countFutex(mine, -1)
		s.futexMu.Unlock()
		return -int64(syscall.EAGAIN)
	}
	key := keyOf(p.mem, uaddr, private) // after CopyIn: the page is present
	if key != mine {
		countFutex(mine, -1) // a shared page's word: no private call finds it
	}
	s.futexes[key] = append(s.futexes[key], w)
	s.futexMu.Unlock()
	t.futexAt.Store(uaddr)
	t.futexIs.Store(val)
	defer t.futexAt.Store(0)

	var expire <-chan time.Time
	if timeout >= 0 {
		tm := time.NewTimer(timeout)
		defer tm.Stop()
		expire = tm.C
	}
	res := int64(0)
	select {
	case <-w.woken:
		return 0
	case <-expire:
		res = -int64(syscall.ETIMEDOUT)
	case <-t.cancel():
		res = -int64(syscall.EINTR)
	}
	s.futexMu.Lock()
	defer s.futexMu.Unlock()
	select {
	case <-w.woken: // woken while giving up: the wake counts
		return 0
	default:
	}
	s.futexRemove(w)
	return res
}

// futexRemove takes w out of whatever queue holds it (futexMu held).
func (s *System) futexRemove(w *futexWaiter) {
	for k, q := range s.futexes {
		for i, o := range q {
			if o == w {
				countFutex(k, -1)
				s.futexes[k] = append(q[:i:i], q[i+1:]...)
				if len(s.futexes[k]) == 0 {
					delete(s.futexes, k)
				}
				return
			}
		}
	}
}

// futexWake wakes up to n waiters on (mem, uaddr) whose bitset matches.
func (s *System) futexWake(mem *Mem, uaddr uint64, n int, bitset uint32, private bool) int {
	s.futexMu.Lock()
	defer s.futexMu.Unlock()
	return s.futexWakeLocked(keyOf(mem, uaddr, private), n, bitset)
}

func (s *System) futexWakeLocked(key futexKey, n int, bitset uint32) int {
	woke := 0
	var rest []*futexWaiter
	for _, w := range s.futexes[key] {
		if woke < n && w.bitset&bitset != 0 {
			close(w.woken)
			woke++
		} else {
			rest = append(rest, w)
		}
	}
	if len(rest) == 0 {
		delete(s.futexes, key)
	} else {
		s.futexes[key] = rest
	}
	countFutex(key, -woke)
	return woke
}

// futexRequeue wakes n waiters on uaddr and moves up to max of the rest to
// uaddr2; with cmp, only if the word at uaddr still holds val3. All of it
// under one hold of futexMu.
func (s *System) futexRequeue(mem *Mem, uaddr, uaddr2 uint64, n, max int, cmp bool, val3 uint32, private bool) int64 {
	s.futexMu.Lock()
	defer s.futexMu.Unlock()
	if cmp {
		var word [4]byte
		if err := mem.CopyIn(uaddr, word[:]); err != nil {
			return errno(err)
		}
		if binary.LittleEndian.Uint32(word[:]) != val3 {
			return -int64(syscall.EAGAIN)
		}
	}
	from, to := keyOf(mem, uaddr, private), keyOf(mem, uaddr2, private)
	woke := s.futexWakeLocked(from, n, ^uint32(0))
	q := s.futexes[from]
	k := min(max, len(q))
	countFutex(to, k)
	countFutex(from, -k)
	s.futexes[to] = append(s.futexes[to], q[:k]...)
	if k == len(q) {
		delete(s.futexes, from)
	} else {
		s.futexes[from] = q[k:]
	}
	return int64(woke + k)
}

// futexDrop forgets every waiter of an address space that is going away.
func (s *System) futexDrop(mem *Mem) {
	s.futexMu.Lock()
	defer s.futexMu.Unlock()
	for k, q := range s.futexes {
		if k.mem == mem {
			countFutex(k, -len(q))
			delete(s.futexes, k)
		}
	}
}

const sysFutex = 202

func init() { ttable[sysFutex] = sysFutexFn }
