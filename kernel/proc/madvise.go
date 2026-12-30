package proc

// madvise.go - madvise(2) as Linux answers it (W44-S03; was limits.go's
// DONTNEED alone): an unknown advice is EINVAL (HotSpot probes
// MADV_POPULATE_WRITE with madvise(NULL, 0, ...)), a range with holes
// ENOMEM; DONTNEED, FREE and REMOVE zero the range (pages in areas fill
// again on touch); POPULATE_READ and POPULATE_WRITE fault every page in now;
// DONTFORK and WIPEONFORK mark areas fork leaves out or gives the child
// empty (DOFORK, KEEPONFORK undo them); DONTDUMP and DODUMP mark areas a core
// dump leaves out (W44-S05 reads it). The rest (hints, huge pages, merging,
// cold, pageout) are taken and change nothing: Burrow has no swap, no
// transparent huge pages and no merging. Must never fail a hint Linux takes.
// Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S03).

import "syscall"

const (
	madvNormal = iota
	madvRandom
	madvSequential
	madvWillneed
	madvDontneed
	madvFree           = 8
	madvRemove         = 9
	madvDontfork       = 10
	madvDofork         = 11
	madvMergeable      = 12
	madvUnmergeable    = 13
	madvHugepage       = 14
	madvNohugepage     = 15
	madvDontdump       = 16
	madvDodump         = 17
	madvWipeonfork     = 18
	madvKeeponfork     = 19
	madvCold           = 20
	madvPageout        = 21
	madvPopulateRead   = 22
	madvPopulateWrite  = 23
	madvDontneedLocked = 24
	madvCollapse       = 25
)

// forkAdvice is what fork does with an area (MADV_DONTFORK, WIPEONFORK).
type forkAdvice uint8

const (
	forkCopy forkAdvice = iota // the child shares it copy-on-write
	forkSkip                   // the child has nothing there
	forkWipe                   // the child has the area, empty
)

// madvise(addr, len, advice).
func sysMadviseFn(p *Process, a [6]uint64) (int64, bool) {
	start, advice := a[0], a[2]
	n := pageUp(a[1])
	if start%PageSize != 0 || n < a[1] || start+n < start || !knownAdvice(advice) {
		return ok(-int64(syscall.EINVAL))
	}
	if n == 0 {
		return ok(0)
	}
	m := p.mem
	holes := !m.Mapped(start, n) // Linux applies the advice to what is mapped, then says ENOMEM
	switch advice {
	case madvDontneed, madvFree, madvRemove, madvDontneedLocked:
		if advice == madvRemove {
			m.punchShared(start, start+n)
		}
		m.Zero(start, n)
	case madvPopulateRead, madvPopulateWrite:
		if holes {
			return ok(-int64(syscall.ENOMEM))
		}
		return ok(m.populate(start, n, advice == madvPopulateWrite))
	case madvDontfork, madvDofork, madvWipeonfork, madvKeeponfork:
		f := map[uint64]forkAdvice{madvDontfork: forkSkip, madvDofork: forkCopy, madvWipeonfork: forkWipe, madvKeeponfork: forkCopy}[advice]
		m.adviseAreas(start, start+n, func(ar *area) { ar.fork = f })
	case madvDontdump, madvDodump:
		m.adviseAreas(start, start+n, func(ar *area) { ar.noDump = advice == madvDontdump })
	}
	if holes {
		return ok(-int64(syscall.ENOMEM))
	}
	return ok(0)
}

// punchShared is MADV_REMOVE of the shared objects mapped in [lo, hi): what
// is there is gone for every process (BUG-0323). A sealed one keeps it.
func (m *Mem) punchShared(lo, hi uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.areaPartsLocked(lo, hi) {
		if a.shm != nil && !a.shm.sealedAgainstWrites() && !a.readOnly {
			a.shm.punch(a.off, int64(a.end-a.start))
		}
	}
}

func knownAdvice(v uint64) bool {
	return v <= madvDontneed || v >= madvFree && v <= madvCollapse
}

// populate faults every page of [va, va+n) in, as a read or a write would:
// EFAULT where the access is not allowed, ENOMEM where no frame is left.
func (m *Mem) populate(va, n uint64, write bool) int64 {
	for p := va; p < va+n; p += PageSize {
		switch m.FaultIn(p, write) {
		case FaultNoMem:
			return -int64(syscall.ENOMEM)
		case FaultSignal, FaultBus:
			return -int64(syscall.EFAULT)
		}
	}
	return 0
}

// adviseAreas changes the areas inside [lo, hi) with set, splitting at the
// edges (as reprotect does for prot).
func (m *Mem) adviseAreas(lo, hi uint64, set func(*area)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.changeAreasLocked(lo, hi, set)
}

// forkAreasLocked is the child's areas: every one but MADV_DONTFORK's.
// skip says which of m's pages the child does not get (DONTFORK and
// WIPEONFORK areas'); nil when no area says either (m.mu held).
func (m *Mem) forkAreasLocked() (areas []area, skip func(va uint64) bool) {
	areas = make([]area, 0, len(m.areas))
	marked := false
	for _, a := range m.areas {
		if a.fork != forkCopy {
			marked = true
		}
		if a.fork != forkSkip {
			a.locked = false // fork's child inherits no mlock (W53-S01)
			areas = append(areas, a)
		}
	}
	if !marked {
		return areas, nil
	}
	return areas, func(va uint64) bool {
		a, in := m.areaAt(va)
		return in && a.fork != forkCopy
	}
}

// DumpSkipped says whether va's area was marked MADV_DONTDUMP (W44-S05's
// core dumps; tests).
func (m *Mem) DumpSkipped(va uint64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, in := m.areaAt(va)
	return in && a.noDump
}
