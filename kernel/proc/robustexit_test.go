package proc_test

// robustexit_test.go - W41-S10, BUG-0142: a dying thread's robust list, as Linux's
// exit_robust_list: words it owns become FUTEX_OWNER_DIED (keeping
// FUTEX_WAITERS), the op-pending entry too, another owner's word is left
// alone, and a list that loops ends at the limit.

import (
	"encoding/binary"
	"testing"

	"burrow/kernel/proc"
)

const (
	waiters   = 0x80000000
	ownerDied = 0x40000000
)

func TestBug0142ExitRobustMarksOwnerDied(t *testing.T) {
	m, _ := newMem(t)
	const va, head, e1, e2, e3, off, tid = 0x10000, 0x10000, 0x10100, 0x10200, 0x10300, 16, 77
	if err := m.MapAnon(va, proc.PageSize, proc.ProtWrite); err != nil {
		t.Fatal(err)
	}
	put64 := func(at, v uint64) {
		var b [8]byte
		binary.LittleEndian.PutUint64(b[:], v)
		if err := m.CopyOut(at, b[:]); err != nil {
			t.Fatal(err)
		}
	}
	put32 := func(at uint64, v uint32) {
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], v)
		if err := m.CopyOut(at, b[:]); err != nil {
			t.Fatal(err)
		}
	}
	get32 := func(at uint64) uint32 {
		var b [4]byte
		if err := m.CopyIn(at, b[:]); err != nil {
			t.Fatal(err)
		}
		return binary.LittleEndian.Uint32(b[:])
	}
	put64(head, e1)    // list.next
	put64(head+8, off) // futex_offset
	put64(head+16, e3) // list_op_pending
	put64(e1, e2)      // e1 -> e2 -> head
	put64(e2, head)
	put32(e1+off, tid|waiters) // owned, with a waiter
	put32(e2+off, 78)          // another thread's
	put32(e3+off, tid)         // being locked when it died
	proc.ExitRobust(m, head, tid)
	if got := get32(e1 + off); got != waiters|ownerDied {
		t.Errorf("owned word = %#x, want %#x", got, waiters|ownerDied)
	}
	if got := get32(e2 + off); got != 78 {
		t.Errorf("another's word = %#x, want 78", got)
	}
	if got := get32(e3 + off); got != ownerDied {
		t.Errorf("pending word = %#x, want %#x", got, ownerDied)
	}
	put64(head, e1) // a loop: e1 -> e1
	put64(head+16, 0)
	put64(e1, e1)
	put32(e1+off, tid)
	proc.ExitRobust(m, head, tid) // must return
	if got := get32(e1 + off); got != ownerDied {
		t.Errorf("looped word = %#x, want %#x", got, ownerDied)
	}
}
