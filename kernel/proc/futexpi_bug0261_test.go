package proc_test

// futexpi_bug0261_test.go - BUG-0261: futex had no priority-inheritance
// operations. musl's pthread_mutexattr_setprotocol(PTHREAD_PRIO_INHERIT)
// asks the kernel once with FUTEX_LOCK_PI on a free word and returns that
// call's errno; Burrow's ENOSYS made PulseAudio's pa_mutex_new assert
// (r == 0 || r == ENOTSUP) and abort mpv as soon as it looked for an audio
// output. LOCK_PI takes a free word for the caller's TID, fails EDEADLK on
// its own lock, and otherwise sets FUTEX_WAITERS and sleeps until UNLOCK_PI
// hands it the lock; TRYLOCK_PI never sleeps; only the owner may unlock.

import (
	"syscall"
	"testing"
	"time"

	"burrow/kernel/proc"
)

const (
	futexLockPI    = 6
	futexUnlockPI  = 7
	futexTrylockPI = 8
	futexWaiters   = 0x80000000
)

func TestBug0261FutexPI(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	r.running(p)
	word := uint64(scratch + 64)
	r.put(p, word, make([]byte, 4))
	val := func() uint32 { return le.Uint32(read(p, word, 4)) }
	tid2, nt2 := r.spawnThread(p, scratch+0x800, 0, scratch+16, scratch+24)

	if got := r.call(p, 202, word, futexLockPI|128); got != 0 || val() != uint32(p.PID) {
		t.Fatalf("LOCK_PI on a free word = %d, word %#x; want 0 and the pid %d", got, val(), p.PID)
	}
	if got := r.call(p, 202, word, futexLockPI|128); got != -int64(syscall.EDEADLK) {
		t.Errorf("LOCK_PI by the owner = %d, want EDEADLK", got)
	}
	if got := r.callAs(nt2, 202, word, futexTrylockPI|128); got != -int64(syscall.EAGAIN) {
		t.Errorf("TRYLOCK_PI on a held lock = %d, want EAGAIN", got)
	}
	if got := r.callAs(nt2, 202, word, futexUnlockPI|128); got != -int64(syscall.EPERM) {
		t.Errorf("UNLOCK_PI by another thread = %d, want EPERM", got)
	}

	r.nu.Inject(proc.Request{TID: nt2, Nr: 202, Args: [6]uint64{word, futexLockPI | 128}})
	deadline := time.Now().Add(2 * time.Second)
	for val()&futexWaiters == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if val() != uint32(p.PID)|futexWaiters {
		t.Fatalf("a waiter leaves the word %#x, want the pid with FUTEX_WAITERS", val())
	}
	if got := r.call(p, 202, word, futexUnlockPI|128); got != 0 {
		t.Fatalf("UNLOCK_PI by the owner = %d", got)
	}
	if got := r.await(nt2); got != 0 || val() != uint32(tid2) {
		t.Errorf("the waiter's LOCK_PI = %d, word %#x; want 0 and its tid %d (no waiters left)", got, val(), tid2)
	}
	if got := r.callAs(nt2, 202, word, futexUnlockPI|128); got != 0 || val() != 0 {
		t.Errorf("the last UNLOCK_PI = %d, word %#x; want 0 and a free word", got, val())
	}
	if got := r.call(p, 202, word, futexTrylockPI|128); got != 0 || val() != uint32(p.PID) {
		t.Errorf("TRYLOCK_PI on a free word = %d, word %#x", got, val())
	}
}

// A thread that dies holding a PI lock on its robust list hands it to the
// thread asleep in LOCK_PI, marked FUTEX_OWNER_DIED (musl's EOWNERDEAD).
func TestBug0261FutexPIOwnerDied(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	r.running(p)
	head, entry := uint64(scratch+256), uint64(scratch+512)
	const off = 16
	word := entry + off
	put64 := func(at, v uint64) {
		b := make([]byte, 8)
		le.PutUint64(b, v)
		r.put(p, at, b)
	}
	put64(head, entry|1) // a PI entry
	put64(head+8, off)
	put64(head+16, 0)
	put64(entry, head)
	r.put(p, word, make([]byte, 4))
	val := func() uint32 { return le.Uint32(read(p, word, 4)) }
	tid2, nt2 := r.spawnThread(p, scratch+0x800, 0, scratch+16, scratch+24)
	if got := r.callAs(nt2, 273, head, 24); got != 0 { // set_robust_list
		t.Fatalf("set_robust_list = %d", got)
	}
	if got := r.callAs(nt2, 202, word, futexLockPI); got != 0 || val() != uint32(tid2) {
		t.Fatalf("the thread's LOCK_PI = %d, word %#x", got, val())
	}
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: 202, Args: [6]uint64{word, futexLockPI}})
	deadline := time.Now().Add(2 * time.Second)
	for val()&futexWaiters == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	r.nu.Inject(proc.Request{TID: nt2, Nr: 60}) // exit: the thread alone
	if got := r.await(p.TID()); got != 0 || val() != uint32(p.PID)|0x40000000 {
		t.Errorf("the waiter's LOCK_PI = %d, word %#x; want 0 and its pid with FUTEX_OWNER_DIED", got, val())
	}
}

// In a pid namespace the word holds the TID as the caller's namespace
// names it: musl compares it with its own (gettid's), and podman's
// containers have their own namespace.
func TestBug0261FutexPIInAPidNamespace(t *testing.T) {
	r, p := mountRig(t)
	r.call(p, 22, scratch+2000) // a pipe for init to hand back its word
	rd, wr := uint64(le.Uint32(read(p, scratch+2000, 4))), uint64(le.Uint32(read(p, scratch+2004, 4)))
	word := uint64(scratch + 3000)
	r.put(p, word, make([]byte, 4))
	if e := r.call(p, nrUnshare, newPID); e != 0 {
		t.Fatalf("unshare(CLONE_NEWPID) = %d", e)
	}
	r.call(p, nrFork)
	init := r.newestThread(p.TID())
	if got := r.callAs(init, 202, word, futexLockPI|128); got != 0 {
		t.Fatalf("init's LOCK_PI = %d", got)
	}
	r.callAs(init, 1, wr, word, 4)
	if n := r.call(p, 0, rd, scratch+4000, 4); n != 4 || le.Uint32(read(p, scratch+4000, 4)) != 1 {
		t.Errorf("init's locked word = %#x, want 1 (its tid there)", le.Uint32(read(p, scratch+4000, 4)))
	}
	if got := r.callAs(init, 202, word, futexLockPI|128); got != -int64(syscall.EDEADLK) {
		t.Errorf("init's second LOCK_PI = %d, want EDEADLK", got)
	}
	if got := r.callAs(init, 202, word, futexUnlockPI|128); got != 0 {
		t.Errorf("init's UNLOCK_PI = %d, want 0", got)
	}
}
