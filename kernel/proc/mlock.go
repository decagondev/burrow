package proc

// mlock.go - mlock, mlock2, munlock, mlockall and munlockall as Linux
// answers them (W53-S01: gpg-agent and KeePassXC lock the pages that hold
// secrets). Burrow has no swap, so every page already stays in memory: a
// lock is a mark on the areas, counted against RLIMIT_MEMLOCK for a process
// without CAP_IPC_LOCK (past it ENOMEM, a limit of 0 EPERM), and the pages
// are faulted in as Linux does (not with MLOCK_ONFAULT). The start is
// rounded down to a page, a range with a hole is ENOMEM, and fork's child
// inherits no lock. MCL_FUTURE is accepted and changes nothing later.
// Must never refuse a lock Linux grants. Docs: WAVE-53-alpine-programs.md (S01).

import "syscall"

const (
	rlimitMemlock = 8
	// defaultMemlockBytes is RLIMIT_MEMLOCK until a process sets it, as on Linux.
	defaultMemlockBytes = 8 << 20
	mlockOnfault        = 1 // MLOCK_ONFAULT
	mclCurrent          = 1
	mclFuture           = 2
	mclOnfault          = 4
)

// mlockRange is the page-aligned [lo, hi) of mlock's (start, len), or an errno.
func mlockRange(start, n uint64) (uint64, uint64, int64) {
	lo := pageDown(start)
	hi := pageUp(start + n)
	if start+n < start || hi < start+n {
		return 0, 0, -int64(syscall.EINVAL)
	}
	return lo, hi, 0
}

// mlock(start, len) and mlock2(start, len, flags).
func sysMlockFn(p *Process, a [6]uint64, flags uint64) int64 {
	if flags&^mlockOnfault != 0 {
		return -int64(syscall.EINVAL)
	}
	lo, hi, e := mlockRange(a[0], a[1])
	if e != 0 || lo == hi {
		return e
	}
	m := p.mem
	if !m.Mapped(lo, hi-lo) {
		return -int64(syscall.ENOMEM)
	}
	if e := p.mayLock(m.unlockedBytes(lo, hi)); e != 0 {
		return e
	}
	m.adviseAreas(lo, hi, func(ar *area) { ar.locked = true })
	if flags&mlockOnfault == 0 {
		m.populate(lo, hi-lo, false)
	}
	return 0
}

// mayLock says whether p may lock n more bytes (RLIMIT_MEMLOCK).
func (p *Process) mayLock(n uint64) int64 {
	if c := p.Cred(); c.capable(capIPCLock) {
		return 0
	}
	p.mu.Lock()
	soft, _ := p.limits(rlimitMemlock)
	p.mu.Unlock()
	switch {
	case soft == 0:
		return -int64(syscall.EPERM)
	case soft != rlimInfinity && p.mem.LockedBytes()+n > soft:
		return -int64(syscall.ENOMEM)
	}
	return 0
}

// munlock(start, len): the range's pages are no longer locked.
func sysMunlockFn(p *Process, a [6]uint64) (int64, bool) {
	lo, hi, e := mlockRange(a[0], a[1])
	if e != 0 || lo == hi {
		return ok(e)
	}
	if !p.mem.Mapped(lo, hi-lo) {
		return ok(-int64(syscall.ENOMEM))
	}
	p.mem.adviseAreas(lo, hi, func(ar *area) { ar.locked = false })
	return ok(0)
}

// mlockall(flags): with MCL_CURRENT every mapped area is locked.
func sysMlockallFn(p *Process, a [6]uint64) (int64, bool) {
	flags := a[0]
	if flags == 0 || flags&^(mclCurrent|mclFuture|mclOnfault) != 0 || flags == mclOnfault {
		return ok(-int64(syscall.EINVAL))
	}
	if flags&mclCurrent == 0 {
		return ok(0)
	}
	m := p.mem
	if e := p.mayLock(m.unlockedBytes(0, ^uint64(0))); e != 0 {
		return ok(e)
	}
	m.adviseAreas(0, ^uint64(0), func(ar *area) { ar.locked = true })
	return ok(0)
}

// LockedBytes is how much of m is locked (mlock), for RLIMIT_MEMLOCK and
// /proc/<pid>/status's VmLck.
func (m *Mem) LockedBytes() uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	var n uint64
	for _, a := range m.areas {
		if a.locked {
			n += a.end - a.start
		}
	}
	return n
}

// unlockedBytes is how much of [lo, hi) is mapped and not yet locked.
func (m *Mem) unlockedBytes(lo, hi uint64) uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	var n uint64
	for _, a := range m.areas {
		if !a.locked && a.end > lo && a.start < hi {
			n += min(a.end, hi) - max(a.start, lo)
		}
	}
	return n
}

func init() {
	table[149] = func(p *Process, a [6]uint64) (int64, bool) { return ok(sysMlockFn(p, a, 0)) }
	table[325] = func(p *Process, a [6]uint64) (int64, bool) { return ok(sysMlockFn(p, a, a[2])) } // mlock2
	table[150] = sysMunlockFn
	table[151] = sysMlockallFn
	table[152] = func(p *Process, a [6]uint64) (int64, bool) { // munlockall
		p.mem.adviseAreas(0, ^uint64(0), func(ar *area) { ar.locked = false })
		return ok(0)
	}
}
