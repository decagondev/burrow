package proc_test

// bug0317_test.go - BUG-0317 and BUG-0318, found by the manual's second
// reading (W58-S08): a futex requeue of -1 waiters took the kernel down;
// and what execve, fork, limits, names and waits did unlike their pages.

import (
	"syscall"
	"testing"
	"time"

	"burrow/kernel/proc"
)

func TestBUG0317NegativeRequeue(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	minus := uint64(0xFFFFFFFF)
	for _, op := range []uint64{3, 4, 131, 132} { // FUTEX_REQUEUE, FUTEX_CMP_REQUEUE, and private
		if e := r.call(p, nrFutex, scratch, op, 1, minus, scratch+4, 0); e != -int64(syscall.EINVAL) {
			t.Errorf("op %d moving -1 waiters = %d, want EINVAL", op, e)
		}
		if e := r.call(p, nrFutex, scratch, op, minus, 1, scratch+4, 0); e != -int64(syscall.EINVAL) {
			t.Errorf("op %d waking -1 waiters = %d, want EINVAL", op, e)
		}
	}
	if e := r.call(p, 39); e != int64(p.PID) {
		t.Errorf("getpid afterwards = %d", e)
	}
}

func TestBUG0318ExecErrors(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	name := r.str(p, scratch, "/bin/prog")
	argv := make([]byte, 16)
	le.PutUint64(argv, 0x10) // a string that is not there
	r.put(p, scratch+256, argv)
	if e := r.call(p, 59, name, scratch+256, 0); e != -int64(syscall.EFAULT) {
		t.Errorf("execve with a bad argument = %d, want EFAULT", e)
	}
}

func TestBUG0318ScriptWithoutNewline(t *testing.T) {
	r, _ := vfsRig(t)
	p := r.spawn()
	r.write(p, "/tmp/s", "#!/bin/prog")
	r.call(p, nrChmod, r.str(p, scratch, "/tmp/s"), 0o755)
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: 59, Args: [6]uint64{r.str(p, scratch, "/tmp/s"), 0, 0}})
	if e := r.await(p.TID()); e != 0 {
		t.Errorf("a script of one line without a newline = %d", e)
	}
}

func TestBUG0318NamesAndWaits(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	end := uint64(proc.StackTop) - 4
	r.put(p, end, []byte("abc\x00")) // the last bytes there are
	if e := r.call(p, 157, 15, end); e != 0 {
		t.Errorf("PR_SET_NAME of a name at the end of memory = %d", e)
	}
	kidPID := r.call(p, 57)
	kid := r.newestThread(p.TID())
	r.callAs(kid, 157, 16, scratch)
	r.callAs(kid, 1, 1, scratch, 3)
	if got := r.console.String(); got != "abc" {
		t.Errorf("fork child %d is called %q, want its parent's name", kidPID, got)
	}
	if e := r.call(p, 61, ^uint64(0), 0, 1|0x100, 0); e != -int64(syscall.EINVAL) {
		t.Errorf("wait4 with an unknown option = %d, want EINVAL", e)
	}
	if e := r.call(p, 247, 1, 0, 0, 4|1, 0); e != -int64(syscall.EINVAL) {
		t.Errorf("waitid(P_PID, 0) = %d, want EINVAL", e)
	}
}

func TestBUG0318AddressSpaceLimitOfZero(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	r.put(p, scratch, make([]byte, 16))
	if e := r.call(p, 160, 9, scratch); e != 0 {
		t.Fatalf("setrlimit = %d", e)
	}
	if e := r.call(p, 9, 0, 4096, 3, 0x22, ^uint64(0), 0); e != -int64(syscall.ENOMEM) {
		t.Errorf("mmap with RLIMIT_AS 0 = %d, want ENOMEM", e)
	}
}

// A process that shares its memory ends: the word it named is 0 and the
// other hears, as a thread's end does.
func TestBUG0318ClearTIDOfASharingProcess(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	word := uint64(scratch + 0x300)
	r.put(p, word, []byte{9, 0, 0, 0})
	const flags = 0x100 | 0x00200000 | 17 // CLONE_VM | CLONE_CHILD_CLEARTID | SIGCHLD
	if e := r.call(p, 56, flags, scratch+0x800, 0, word, 0); e <= 0 {
		t.Fatalf("clone = %d", e)
	}
	kid := r.newestThread(p.TID())
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: nrFutex, Args: [6]uint64{word, 0, 9}})
	time.Sleep(20 * time.Millisecond)
	r.nu.Inject(proc.Request{TID: kid, Nr: 231})
	if e := r.await(p.TID()); e != 0 {
		t.Errorf("the wait on the child's word = %d", e)
	}
}
