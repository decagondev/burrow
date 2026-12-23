package proc

// quickshare.go - Go's half of the nucleus answering first touches of
// anonymous memory by itself (W55-S02, BUG-0276; nucleus/quickfill.c). Two
// frames per address space are shared with it: the ranges it may fill with
// zeros, which are Mem's plain anonymous areas, and the log of what it
// filled. The share's owner word is a lock between the two sides: Go holds
// it exactly as long as Mem's own lock, and reads the log as it takes it, so
// Mem.pages is complete for whoever holds the lock and no caller knows of
// the log (PIT-224); and a range is cut before the pages under it go, with
// the nucleus shut out from the one to the other (PIT-225).
//
// Where a memory limit applies (memory.max or memory.high, cgcharge.go), or
// a core is being written, no range is shared: every touch is asked for, and
// Go refuses it, counts it or holds it as before.
// Docs: docs/03-decisions/ADR-0020-quick-answers.md.

import (
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"
)

// The share's layout, mirrored from nucleus/quickfill.h.
const (
	quickFree = 0 // QF_FREE
	quickGo   = 1 // QF_GO

	quickRanges     = 128
	quickLogEntries = 256

	quickWaiterSlots = 128
)

type quickRange struct{ start, end, prot uint64 } // start == end: unused

type quickShareFrame struct {
	owner, logCount uint32
	ranges          [quickRanges]quickRange
	futexOn, _      uint32                   // quickfutex.go: the nucleus may answer futex calls
	waiters         [quickWaiterSlots]uint32 // and how many wait, by quickWaiterSlot
}

type quickLogEntry struct{ va, paProt uint64 }

// QuickFiller is what a Nucleus may also offer: first touches filled from
// the share in the frames share and log (nu_as_quickfill, W55-S02).
type QuickFiller interface {
	QuickFill(as, share, log uint64) error
}

// quickShare is one address space's share. Its frames are the kernel's, not
// charged to the process's cgroup.
type quickShare struct {
	share *quickShareFrame
	log   *[quickLogEntries]quickLogEntry
	pa    [2]uint64
	next  int // the range to give up next when all are used
}

// memLock is Mem's lock: a mutex, and the share's owner word while it is held.
type memLock struct {
	mu sync.Mutex
	m  *Mem
}

func (l *memLock) Lock() { l.mu.Lock(); l.take() }

func (l *memLock) TryLock() bool {
	if !l.mu.TryLock() {
		return false
	}
	l.take()
	return true
}

func (l *memLock) Unlock() {
	if l.m != nil && l.m.quick != nil {
		atomic.StoreUint32(&l.m.quick.share.owner, quickFree)
	}
	l.mu.Unlock()
}

// take waits for the nucleus to finish the fault it is filling, a few
// microseconds with interrupts off on another CPU, and reads the log.
func (l *memLock) take() {
	if l.m == nil || l.m.quick == nil {
		return
	}
	s := l.m.quick.share
	for i := 1; !atomic.CompareAndSwapUint32(&s.owner, quickFree, quickGo); i++ {
		if i%1000 == 0 {
			runtime.Gosched()
		}
	}
	if s.logCount > 0 {
		l.m.readQuickLogLocked()
	}
}

// readQuickLogLocked makes the pages the nucleus filled m's own.
func (m *Mem) readQuickLogLocked() {
	filled := m.quick.log[:m.quick.share.logCount]
	for _, e := range filled {
		va, pa := e.va, pageDown(e.paProt)
		if old, dup := m.pages[va]; dup { // two frames for one page: the memory is not to be trusted
			panic(fmt.Sprintf("proc: the nucleus filled %#x with %#x, it had %#x", va, pa, old.pa))
		}
		m.pages[va] = page{pa: pa, prot: Prot(e.paProt % PageSize)}
	}
	m.quick.share.logCount = 0
	if g := m.cg.Load(); g != nil {
		chargeFilled(m.rawNu(), g, filled)
		if g.Tree().MemLimited(g) { // a limit set since the ranges were shared
			m.quickCutLocked(0, UserTop)
		}
	}
}

// startQuickLocked shares two frames with the nucleus, if it can use them
// and has them to spare. A process that never touches anonymous memory of
// its own (a fork that goes on to execve) never gets here.
func (m *Mem) startQuickLocked() bool {
	if m.quick != nil || m.noQuick {
		return m.quick != nil
	}
	m.noQuick = true // unless it works out
	nu := m.rawNu()
	f, can := nu.(QuickFiller)
	if !can {
		return false
	}
	a, err := nu.PageAlloc()
	if err != nil {
		return false
	}
	b, err := nu.PageAlloc()
	if err != nil {
		nu.PageFree(a)
		return false
	}
	q := &quickShare{pa: [2]uint64{a, b}}
	q.share = (*quickShareFrame)(unsafe.Pointer(&nu.Frame(a)[0]))
	q.log = (*[quickLogEntries]quickLogEntry)(unsafe.Pointer(&nu.Frame(b)[0]))
	atomic.StoreUint32(&q.share.owner, quickGo) // our lock is held
	if f.QuickFill(m.as, a, b) != nil {
		nu.PageFree(a)
		nu.PageFree(b)
		return false
	}
	m.quick = q
	return true
}

// stopQuickLocked gives the share's frames back: the space is destroyed.
func (m *Mem) stopQuickLocked() {
	if q := m.quick; q != nil {
		m.quick, m.noQuick = nil, true
		m.rawNu().PageFree(q.pa[0])
		m.rawNu().PageFree(q.pa[1])
	}
}

// quickAllowLocked lets the nucleus fill a's pages, if a fills with zeros
// and nobody has to be asked first.
func (m *Mem) quickAllowLocked(a area) {
	if !a.plainAnon() || a.end <= a.start || m.quickHeld {
		return
	}
	if g := m.cg.Load(); g != nil && g.Tree().MemLimited(g) || !m.startQuickLocked() {
		return
	}
	q := m.quick
	at := -1
	for i := range q.share.ranges {
		r := &q.share.ranges[i]
		if r.start <= a.start && r.end >= a.end {
			return // a range is never wider than its area, so r is a
		}
		if r.start >= a.start && r.end <= a.end { // unused, or a part of a
			*r = quickRange{}
			at = i
		}
	}
	if at < 0 {
		at = q.next
		q.next = (q.next + 1) % quickRanges
	}
	q.share.ranges[at] = quickRange{a.start, a.end, uint64(a.prot)}
}

// quickCutLocked takes [lo, hi) out of the ranges. Of a range with both ends
// outside only the lower part stays: the upper one's next touch shares it again.
func (m *Mem) quickCutLocked(lo, hi uint64) {
	if m.quick == nil {
		return
	}
	for i := range m.quick.share.ranges {
		r := &m.quick.share.ranges[i]
		switch {
		case r.end <= lo || r.start >= hi:
		case r.start < lo:
			r.end = lo
		case r.end > hi:
			r.start = hi
		default:
			*r = quickRange{}
		}
	}
}

// askForTouches has every first touch asked for again until the areas are
// shared anew; held keeps it so (a core is being written).
func (m *Mem) askForTouches(held bool) {
	m.mu.Lock()
	m.quickHeld = m.quickHeld || held
	m.quickCutLocked(0, UserTop)
	m.mu.Unlock()
}

// rawNu is m's nucleus without the charging (cgcharge.go).
func (m *Mem) rawNu() Nucleus { return uncharged(m.nu) }
