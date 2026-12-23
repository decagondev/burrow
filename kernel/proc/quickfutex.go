package proc

// quickfutex.go - what the nucleus needs to know to answer futex calls that
// wait for nothing (W55-S03, nucleus/quickfutex.c): how many wait at an
// address, and whether anybody wants to see the calls. Every path that puts
// a waiter in a queue or takes one out counts it here, under futexMu; a
// waiter is counted before its word is read.
//
// futexOn is set by a thread none of whose calls anybody looks at, and
// taken away by whatever starts to look: a seccomp filter or promises that
// do not allow futex outright, a tracer, an audit rule, another process in
// the same memory. Setting it is checked again after it is done, so one of
// the two sides always sees the other.
// Docs: docs/03-decisions/ADR-0020-quick-answers.md.

import (
	"sync/atomic"

	"burrow/kernel/seccomp"
)

const futexNR = 202

// quickWaiterSlot is QF_WAITER_SLOT: addresses share counts, which only
// sends a wake to Go that need not go.
func quickWaiterSlot(va uint64) uint64 { return (va>>2 ^ va>>9) % quickWaiterSlots }

// countFutex counts n more waiters in the queue key. The first one in a
// process makes its share, so none is ever missing from a count.
func countFutex(key futexKey, n int) {
	m := key.mem
	if m == nil || n == 0 {
		return // a shared page's queue: private calls never find it
	}
	m.mu.Lock()
	if m.startQuickLocked() {
		atomic.AddUint32(&m.quick.share.waiters[quickWaiterSlot(key.va)], uint32(n))
	}
	m.mu.Unlock()
}

// offerFutexes lets the nucleus answer the process's futex calls, if t's
// need not be seen by anyone.
func (t *Thread) offerFutexes() {
	m := t.p.mem
	if m.futexOffered.Load() || m.futexHeld.Load() || t.futexWatched() {
		return
	}
	m.setFutexOn(true)
	if m.futexHeld.Load() || t.futexWatched() {
		m.setFutexOn(false)
	}
}

// askForFutexes has every futex call asked for again: at once, and with
// held for good (one thread's filter counts for all).
func (m *Mem) askForFutexes(held bool) {
	if held {
		m.futexHeld.Store(true)
	}
	m.setFutexOn(false)
}

func (m *Mem) setFutexOn(on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if on && !m.startQuickLocked() {
		return
	}
	m.futexOffered.Store(on)
	if m.quick != nil {
		var v uint32
		if on {
			v = 1
		}
		atomic.StoreUint32(&m.quick.share.futexOn, v)
	}
}

// futexWatched says whether a tracer, a filter or audit may want to see
// t's futex calls.
func (t *Thread) futexWatched() bool {
	p := t.p
	if p.mem.Shared() || t.futexFiltered() || p.isTraced() {
		return true
	}
	return p.sys.audit != nil && p.sys.audit.MayWant(futexNR)
}

// futexFiltered says whether t's seccomp chain or its process's promises
// may do anything but allow a futex call.
func (t *Thread) futexFiltered() bool {
	d := seccomp.Data{NR: futexNR, Arch: seccomp.ArchX86_64}
	if pl := t.p.pledge.Load(); pl != nil && !pl.filter.Allowed(&d) {
		return true
	}
	st := t.secLoad()
	return st != nil && st.mode != 0 && (st.mode == secModeStrict || !st.filter.Allowed(&d))
}

// filterChanged is called when t's process has a new filter or promises.
func (t *Thread) filterChanged() {
	if t.futexFiltered() {
		t.p.mem.askForFutexes(true)
	}
}

// auditChanged is called when the audit rules have changed.
func (s *System) auditChanged() {
	if s.audit == nil || !s.audit.MayWant(futexNR) {
		return // the next call Go is asked for offers the rest
	}
	s.mu.Lock()
	pids := make([]int, 0, len(s.byPID))
	for pid := range s.byPID {
		pids = append(pids, pid)
	}
	s.mu.Unlock()
	for _, m := range s.memsOf(pids) {
		m.askForFutexes(false)
	}
}
