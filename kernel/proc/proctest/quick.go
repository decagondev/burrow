package proctest

// quick.go - a Fake that also fills first touches from the share, as
// nucleus/quickfill.c does (W55-S02, proc.QuickFiller), one page a touch:
// for host tests of kernel/proc/quickshare.go. The share is read by its
// offsets, so a layout changed on one side only fails here.
// Test builds only; never part of the kernel.

import (
	"encoding/binary"
	"sync/atomic"
	"syscall"
	"unsafe"

	"burrow/kernel/proc"
)

// Quick is a Fake with nu_as_quickfill.
type Quick struct {
	*Fake
	shares map[uint64][2]uint64 // as -> the share's and the log's frames
}

func NewQuick() *Quick { return &Quick{New(), map[uint64][2]uint64{}} }

// QuickFill implements proc.QuickFiller.
func (q *Quick) QuickFill(as, share, log uint64) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if _, ok := q.spaces[as]; !ok {
		return syscall.EBADF
	}
	if _, dup := q.shares[as]; dup {
		return syscall.EEXIST
	}
	q.shares[as] = [2]uint64{share, log}
	return nil
}

// Shared says whether as has a share.
func (q *Quick) Shared(as uint64) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	_, ok := q.shares[as]
	return ok
}

// Touch is a ring-3 first touch of va in as: true if the nucleus fills the
// page by itself, false if it would ask Go.
func (q *Quick) Touch(as, va uint64, write bool) bool {
	q.mu.Lock()
	at, ok := q.shares[as]
	q.mu.Unlock()
	if !ok {
		return false
	}
	share, log := q.Frame(at[0]), q.Frame(at[1])
	owner := (*uint32)(unsafe.Pointer(&share[0]))
	for !atomic.CompareAndSwapUint32(owner, 0, 2) {
		if atomic.LoadUint32(owner) == 1 {
			return false
		}
	}
	defer atomic.StoreUint32(owner, 0)
	le := binary.LittleEndian
	n := le.Uint32(share[4:])
	for r := share[8:]; len(r) >= 24; r = r[24:] {
		start, end, prot := le.Uint64(r), le.Uint64(r[8:]), le.Uint64(r[16:])
		if va < start || va >= end {
			continue
		}
		p := va &^ (proc.PageSize - 1)
		if write && prot&uint64(proc.ProtWrite) == 0 || n == 256 {
			return false
		}
		if _, there := q.PA(as, p); there {
			return true
		}
		pa, err := q.PageAlloc()
		if err != nil {
			return false
		}
		if err := q.Map(as, p, pa, proc.PageSize, proc.Prot(prot)); err != nil {
			panic(err)
		}
		le.PutUint64(log[16*n:], p)
		le.PutUint64(log[16*n+8:], pa|prot)
		le.PutUint32(share[4:], n+1)
		return true
	}
	return false
}

// The shared words of W55-S03, by their offsets in the share.
const (
	futexOnAt = 8 + 128*24
	waitersAt = futexOnAt + 8
)

// FutexOn says whether Go lets the nucleus answer as's futex calls.
func (q *Quick) FutexOn(as uint64) bool { return q.shareWord(as, futexOnAt) == 1 }

// Waiters is how many threads Go says wait at va, or at an address that
// shares its count.
func (q *Quick) Waiters(as, va uint64) int {
	return int(int32(q.shareWord(as, waitersAt+4*int((va>>2^va>>9)%128))))
}

func (q *Quick) shareWord(as uint64, off int) uint32 {
	q.mu.Lock()
	at, ok := q.shares[as]
	q.mu.Unlock()
	if !ok {
		return 0
	}
	share := q.Frame(at[0])
	if share == nil {
		return 0 // the space is gone
	}
	return atomic.LoadUint32((*uint32)(unsafe.Pointer(&share[off])))
}
