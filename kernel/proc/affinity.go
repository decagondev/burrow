package proc

// affinity.go - sched_getaffinity and sched_setaffinity (W12, W20-S08;
// kept per thread since W29-S03). Every thread has a CPU mask, every CPU
// online at first, inherited by clone and fork; setaffinity keeps the
// online part of what it is given (a mask with no CPU online is EINVAL)
// and getaffinity reports it, so os.process_cpu_count and taskset see
// their own answer. The nucleus's one run queue does not read it: threads
// still run on any CPU (W20-S08). A pid is the caller (0), a
// thread of the caller's, or another process's main thread; a negative one
// or one that is not there is ESRCH, as on Linux (CPython grows its set on
// EINVAL, so EINVAL for a bad pid made it grow until it overflowed).
// Never sleeps; p.mu guards the masks. Docs: POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"syscall"
)

// affinityOf is the thread a pid names for the caller t, or an errno.
func (t *Thread) affinityOf(pid uint64) (*Thread, int64) {
	n := int(int32(pid))
	if n > 0 { // W39-S03: the caller's number
		if n = t.p.in(n); n == 0 {
			return nil, -int64(syscall.ESRCH)
		}
	}
	switch {
	case n < 0:
		return nil, -int64(syscall.ESRCH)
	case n == 0 || n == t.TID:
		return t, 0
	}
	p := t.p
	p.mu.Lock()
	o := p.threads[n]
	p.mu.Unlock()
	if o != nil {
		return o, 0
	}
	p.sys.mu.Lock()
	q := p.sys.byPID[n]
	p.sys.mu.Unlock()
	if q == nil || q.zombie {
		return nil, -int64(syscall.ESRCH)
	}
	q.mu.Lock()
	o = q.threads[q.PID]
	q.mu.Unlock()
	if o == nil {
		return nil, -int64(syscall.ESRCH)
	}
	return o, 0
}

// mask is the thread's CPUs (every online one if it never set any).
func (t *Thread) mask() uint64 {
	t.p.mu.Lock()
	m := t.affinity
	t.p.mu.Unlock()
	if m &= onlineMask(); m == 0 {
		return onlineMask()
	}
	return m
}

// sched_getaffinity(pid, len, mask): 8 bytes written, the mask's size.
func sysSchedGetaffinityFn(t *Thread, a [6]uint64) (int64, bool) {
	o, e := t.affinityOf(a[0])
	if e < 0 {
		return ok(e)
	}
	if a[1] < 8 || a[1]%8 != 0 {
		return ok(-int64(syscall.EINVAL))
	}
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], o.mask())
	if err := t.p.mem.CopyOut(a[2], b[:]); err != nil {
		return ok(errno(err))
	}
	return ok(8)
}

// sched_setaffinity(pid, len, mask): the online CPUs in the mask, kept.
func sysSchedSetaffinityFn(t *Thread, a [6]uint64) (int64, bool) {
	o, e := t.affinityOf(a[0])
	if e < 0 {
		return ok(e)
	}
	if a[1] == 0 {
		return ok(-int64(syscall.EINVAL))
	}
	var b [8]byte
	if err := t.p.mem.CopyIn(a[2], b[:min(a[1], 8)]); err != nil {
		return ok(errno(err))
	}
	m := binary.LittleEndian.Uint64(b[:]) & onlineMask()
	if m == 0 {
		return ok(-int64(syscall.EINVAL))
	}
	if o.p != t.p && !t.p.mayKill(o.p, 0) {
		return ok(-int64(syscall.EPERM))
	}
	o.p.mu.Lock()
	o.affinity = m
	o.p.mu.Unlock()
	return ok(0)
}

func init() {
	ttable[204] = sysSchedGetaffinityFn
	ttable[203] = sysSchedSetaffinityFn
}
