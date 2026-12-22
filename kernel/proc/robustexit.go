package proc

// robustexit.go - W41-S10, BUG-0142: a dying thread's robust list walked as Linux's
// exit_robust_list does: each mutex word it still owns (its tid in the low
// 30 bits) becomes FUTEX_OWNER_DIED, keeping FUTEX_WAITERS, by an atomic
// compare-and-swap, and one waiter is woken when the waiters bit was set,
// so the next locker gets EOWNERDEAD instead of waiting for ever (podman's
// container locks are robust mutexes in /dev/shm; svc's SIGKILL of a
// stopping podman left one held, and every later podman call hung).
// Walked at thread exit and process exit, before the memory goes. Never
// follows more than robustListLimit entries (a loop in the list) and
// never touches a word whose owner is not the dying thread.
// Docs: docs/02-architecture/POSIX_COVERAGE.md (set_robust_list).

import (
	"encoding/binary"
	"sync/atomic"
	"unsafe"
)

const (
	futexWaiters    = 0x80000000
	futexOwnerDied  = 0x40000000
	futexTIDMask    = 0x3fffffff
	robustListLimit = 2048 // Linux's ROBUST_LIST_LIMIT
)

// exitRobust walks t's robust list in mem (the caller holds no locks).
func (t *Thread) exitRobust(mem *Mem, tid int) {
	head := t.robustList
	if head == 0 {
		return
	}
	var h [robustListHeadBytes]byte
	if mem.CopyIn(head, h[:]) != nil {
		return
	}
	next := binary.LittleEndian.Uint64(h[0:])
	offset := int64(binary.LittleEndian.Uint64(h[8:]))
	pending := binary.LittleEndian.Uint64(h[16:])
	// each link's low bit says whether the entry it points to is a PI mutex
	entry, pi := next&^1, next&1 != 0
	for i := 0; entry != head && i < robustListLimit; i++ {
		var w [8]byte
		if mem.CopyIn(entry, w[:]) != nil { // the next link first: the owner's death may change this entry
			return
		}
		link := binary.LittleEndian.Uint64(w[:])
		if entry != pending&^1 {
			t.p.sys.futexDeath(mem, uint64(int64(entry)+offset), uint32(tid), pi)
		}
		entry, pi = link&^1, link&1 != 0
	}
	if pending != 0 {
		t.p.sys.futexDeath(mem, uint64(int64(pending&^1)+offset), uint32(tid), pending&1 != 0)
	}
}

// futexDeath is handle_futex_death: the word at va, if tid owns it.
func (s *System) futexDeath(mem *Mem, va uint64, tid uint32, pi bool) {
	if va%4 != 0 {
		return
	}
	for tries := 0; tries < 16; tries++ {
		var cur [4]byte
		if mem.CopyIn(va, cur[:]) != nil {
			return
		}
		old := binary.LittleEndian.Uint32(cur[:])
		if old&futexTIDMask != tid {
			return
		}
		swapped, err := mem.cas32(va, old, old&futexWaiters|futexOwnerDied)
		if err != nil {
			return
		}
		if !swapped {
			continue // a waiter set FUTEX_WAITERS meanwhile
		}
		if !pi && old&futexWaiters != 0 {
			s.futexWake(mem, va, 1, ^uint32(0), false)
		}
		if pi && old&futexWaiters != 0 { // LOCK_PI's sleepers (futexpi.go)
			s.futexPIOwnerDied(mem, va)
		}
		return
	}
}

// cas32 swaps the aligned word at va from old to new atomically, through
// the frame, so it is atomic against the process's other users of a
// shared page on any CPU.
func (m *Mem) cas32(va uint64, old, new uint32) (bool, error) {
	swapped := false
	err := m.access(va, 4, ProtWrite, true, func(f []byte, off, _, _ int) {
		swapped = atomic.CompareAndSwapUint32((*uint32)(unsafe.Pointer(&f[off])), old, new)
	})
	return swapped, err
}
