package proc_test

// bug0251_test.go - BUG-0251: a record lock taken through a descriptor
// table shared by CLONE_FILES outlived the process that took it, once the
// table's first owner had exited: the table's close hook still named that
// owner, so the last sharer's exit dropped the wrong pid's locks. Found
// while chasing BUG-0252 (W52-S06). Locks belong to the table, as Linux's do.

import (
	"encoding/binary"
	"syscall"
	"testing"
	"time"

	"burrow/kernel/proc"
)

func TestBUG0251LockOutlivesSharer(t *testing.T) {
	r, a := permRig(t)
	path := r.str(a, scratch, "/tmp/parentlock") // before the clone: the child gets a copy
	lk := make([]byte, 32)                       // F_WRLCK over the whole file
	binary.LittleEndian.PutUint16(lk, 1)
	r.put(a, scratch+1024, lk)
	const flags = 0x400 | 17 // CLONE_FILES|SIGCHLD
	r.nu.Inject(proc.Request{TID: a.TID(), Nr: 56, Args: [6]uint64{flags, 0}})
	kid := r.waitNewThread(a.TID())
	if pid := r.await(a.TID()); pid <= 0 {
		t.Fatalf("clone = %d", pid)
	}
	r.nu.Inject(proc.Request{TID: a.TID(), Nr: 231}) // the table's first owner exits
	fd := r.callAs(kid, 257, uint64(0xFFFFFF9C), path, 2|oCREAT, 0o666)
	if fd < 0 {
		t.Fatalf("child's openat = %d", fd)
	}
	if e := r.callAs(kid, 72, uint64(fd), 6, scratch+1024); e != 0 { // F_SETLK
		t.Fatalf("child's lock = %d", e)
	}
	r.nu.Inject(proc.Request{TID: kid, Nr: 231}) // the last sharer exits: its lock goes
	b := r.spawn()
	fb := r.call(b, nrOpen, r.str(b, scratch, "/tmp/parentlock"), 2, 0)
	if fb < 0 {
		t.Fatalf("open = %d", fb)
	}
	r.put(b, scratch+1024, lk)
	for i := 0; ; i++ {
		e := r.call(b, 72, uint64(fb), 6, scratch+1024)
		if e == 0 {
			break
		}
		if e != -int64(syscall.EAGAIN) || i == 100 {
			t.Fatalf("a lock after its holder exited = %d, want 0", e)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
