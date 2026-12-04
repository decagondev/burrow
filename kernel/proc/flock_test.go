package proc_test

// flock_test.go - W43-S02: flock(2) locks are kept with Linux's rules:
// shared beside shared, exclusive refused with LOCK_NB, a blocked waiter
// woken by an unlock and by the holder's last close, conversion both ways,
// EINTR (and SA_RESTART's restart), fork and dup sharing one lock, hard
// links one file, and fcntl's record locks apart.

import (
	"syscall"
	"testing"
	"time"

	"burrow/kernel/proc"
)

const (
	nrFlock                = 73
	lkSH, lkEX, lkNB, lkUN = 1, 2, 4, 8
	oRDWRc                 = 2 | 0x40
	nrDup                  = 32
	wouldBlock             = -int64(syscall.EWOULDBLOCK)
)

func flockRig(t *testing.T) (*rig, *proc.Process, *proc.Process) {
	r, _ := vfsRig(t)
	return r, r.spawn(), r.spawn()
}

func (r *rig) openRW(p *proc.Process, path string) uint64 {
	r.t.Helper()
	fd := r.call(p, 2, r.str(p, scratch, path), oRDWRc, 0o644)
	if fd < 0 {
		r.t.Fatalf("open %s = %d", path, fd)
	}
	return uint64(fd)
}

// started injects a call that is expected to block, and checks it has not
// answered yet.
func (r *rig) started(p *proc.Process, nr uint64, args ...uint64) {
	r.t.Helper()
	var a [6]uint64
	copy(a[:], args)
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: nr, Args: a})
	select {
	case v := <-r.nu.Thread(p.TID()).Replies:
		r.t.Fatalf("call %d answered %d at once, want it to wait", nr, v)
	case <-time.After(20 * time.Millisecond):
	}
}

func TestFlockSharedAndExclusive(t *testing.T) {
	r, a, b := flockRig(t)
	fa, fb := r.openRW(a, "/tmp/lk"), r.openRW(b, "/tmp/lk")
	if r.call(a, nrFlock, fa, lkSH) != 0 || r.call(b, nrFlock, fb, lkSH|lkNB) != 0 {
		t.Fatal("two shared locks")
	}
	if e := r.call(b, nrFlock, fb, lkEX|lkNB); e != wouldBlock {
		t.Errorf("exclusive beside another's shared = %d, want EWOULDBLOCK", e)
	}
	// The refused conversion dropped b's shared lock (Linux: not atomic).
	if e := r.call(a, nrFlock, fa, lkEX|lkNB); e != 0 {
		t.Errorf("a's upgrade after b's lock went = %d", e)
	}
	if e := r.call(b, nrFlock, fb, lkSH|lkNB); e != wouldBlock {
		t.Errorf("shared beside an exclusive = %d, want EWOULDBLOCK", e)
	}
	if r.call(a, nrFlock, fa, lkSH) != 0 || r.call(b, nrFlock, fb, lkSH|lkNB) != 0 {
		t.Error("a's downgrade did not let b share")
	}
	if e := r.call(a, nrFlock, fa, 3); e != -int64(syscall.EINVAL) {
		t.Errorf("LOCK_SH|LOCK_EX = %d, want EINVAL", e)
	}
	if e := r.call(a, nrFlock, 99, lkSH); e != -int64(syscall.EBADF) {
		t.Errorf("a closed descriptor = %d, want EBADF", e)
	}
	// The same description asking again is granted at once.
	if e := r.call(a, nrFlock, fa, lkSH|lkNB); e != 0 {
		t.Errorf("a lock held again = %d", e)
	}
}

func TestFlockWaiterWoken(t *testing.T) {
	r, a, b := flockRig(t)
	fa, fb := r.openRW(a, "/tmp/lk"), r.openRW(b, "/tmp/lk")
	r.call(a, nrFlock, fa, lkEX)
	r.started(b, nrFlock, fb, lkEX)
	r.call(a, nrFlock, fa, lkUN)
	if e := r.await(b.TID()); e != 0 {
		t.Fatalf("the waiter after LOCK_UN = %d", e)
	}
	// And by the holder's last close.
	r.started(a, nrFlock, fa, lkSH)
	r.call(b, 3, fb)
	if e := r.await(a.TID()); e != 0 {
		t.Errorf("the waiter after the holder's close = %d", e)
	}
}

// fork and dup share the description's lock; only its last close drops it.
func TestFlockSharedByDupAndFork(t *testing.T) {
	r, a, b := flockRig(t)
	fa, fb := r.openRW(a, "/tmp/lk"), r.openRW(b, "/tmp/lk")
	r.call(a, nrFlock, fa, lkEX)
	dup := uint64(r.call(a, nrDup, fa))
	r.call(a, 3, fa)
	if e := r.call(b, nrFlock, fb, lkSH|lkNB); e != wouldBlock {
		t.Errorf("after closing one of two descriptors = %d, want the lock kept", e)
	}
	before := b.TID() // the newest thread so far
	child := r.call(a, nrFork)
	kid := r.newestThread(before)
	if child <= 0 {
		t.Fatalf("fork = %d", child)
	}
	if e := r.callAs(kid, nrFlock, dup, lkEX|lkNB); e != 0 {
		t.Errorf("the child's flock on the shared description = %d, want it held already", e)
	}
	r.call(a, 3, dup)
	if e := r.call(b, nrFlock, fb, lkSH|lkNB); e != wouldBlock {
		t.Errorf("after the parent's close = %d, want the child's copy to hold it", e)
	}
	r.callAs(kid, nrFlock, dup, lkUN)
	if e := r.call(b, nrFlock, fb, lkSH|lkNB); e != 0 {
		t.Errorf("after the child's LOCK_UN = %d", e)
	}
}

// Two opens in one process are two descriptions: they conflict.
func TestFlockTwoOpensConflict(t *testing.T) {
	r, a, _ := flockRig(t)
	f1, f2 := r.openRW(a, "/tmp/lk"), r.openRW(a, "/tmp/lk")
	r.call(a, nrFlock, f1, lkEX)
	if e := r.call(a, nrFlock, f2, lkEX|lkNB); e != wouldBlock {
		t.Errorf("a second open's lock = %d, want EWOULDBLOCK", e)
	}
	if e := r.call(a, 86, r.str(a, scratch, "/tmp/lk"), r.str(a, scratch+256, "/tmp/lk2")); e != 0 {
		t.Fatalf("link = %d", e)
	}
	f3 := r.openRW(a, "/tmp/lk2")
	if e := r.call(a, nrFlock, f3, lkSH|lkNB); e != wouldBlock {
		t.Errorf("a hard link's lock = %d, want the same file's conflict", e)
	}
	other := r.openRW(a, "/tmp/other")
	if e := r.call(a, nrFlock, other, lkEX|lkNB); e != 0 {
		t.Errorf("another file = %d", e)
	}
}

// flock and fcntl's record locks do not see each other.
func TestFlockApartFromRecordLocks(t *testing.T) {
	r, a, b := flockRig(t)
	fa, fb := r.openRW(a, "/tmp/lk"), r.openRW(b, "/tmp/lk")
	r.call(a, nrFlock, fa, lkEX)
	buf := make([]byte, 32)
	buf[0] = 1 // F_WRLCK over the whole file
	r.put(b, scratch+1024, buf)
	if e := r.call(b, 72, fb, 6, scratch+1024); e != 0 { // F_SETLK
		t.Errorf("a record lock beside a flock = %d", e)
	}
}

func TestFlockInterrupted(t *testing.T) {
	for _, restart := range []bool{false, true} {
		r, a, b := flockRig(t)
		var flags uint64
		if restart {
			flags = saRestart
		}
		r.install(b, sigINT, flags)
		fa, fb := r.openRW(a, "/tmp/lk"), r.openRW(b, "/tmp/lk")
		r.call(a, nrFlock, fa, lkEX)
		regs := r.running(b)
		regs.RIP = 0x400262
		r.nu.SetRegs(b.TID(), regs)
		r.started(b, nrFlock, fb, lkSH)
		r.sys.Kill(int64(b.PID), sigINT)
		r.await(b.TID())
		h := r.nu.Snapshot(b.TID()).Regs
		uc := make([]byte, 304)
		b.Mem().CopyIn(h.RDX, uc)
		rax, rip := int64(le.Uint64(uc[40+13*8:])), le.Uint64(uc[40+16*8:])
		switch {
		case h.RIP != handlerVA:
			t.Errorf("restart %v: rip %#x, want the handler", restart, h.RIP)
		case !restart && rax != -int64(syscall.EINTR):
			t.Errorf("without SA_RESTART the handler sees rax %d, want -EINTR", rax)
		case restart && (rax != nrFlock || rip != 0x400260):
			t.Errorf("with SA_RESTART: rax %d rip %#x, want flock again at the SYSCALL", rax, rip)
		}
	}
}
