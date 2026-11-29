package proc_test

// pidns_test.go - W39-S03: a pid namespace's init is 1 with no parent, its
// child is 2 with parent 1, the numbers outside are not seen inside, init
// drops a default-handled signal from inside, and when init ends the rest
// of the namespace is killed; clone3 with CLONE_NEWPID (PIT-161).

import (
	"encoding/binary"
	"syscall"
	"testing"
	"time"

	"burrow/kernel/proc"
)

const (
	nrFork, nrGetpid, nrKill, nrClone3 = 57, 39, 62, 435
	sigTerm, sigChld                   = 15, 17
)

// gone waits for global pid to leave the process table, or to be a zombie.
func (r *rig) gone(pid int) bool {
	for i := 0; i < 200; i++ {
		if pr, ok := r.sys.Process(pid); !ok || pr.State == 'Z' {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}

func TestPidNamespace(t *testing.T) {
	r, p := mountRig(t)
	if e := r.call(p, nrUnshare, newPID); e != 0 {
		t.Fatalf("unshare(CLONE_NEWPID) = %d", e)
	}
	if got := r.call(p, nrGetpid); got != int64(p.PID) {
		t.Errorf("the unsharer stays where it was: getpid = %d", got)
	}
	initPID := r.call(p, nrFork)
	init := r.newestThread(p.TID())
	if initPID <= 0 || initPID == 1 {
		t.Fatalf("fork's answer for the namespace's init = %d (the parent's number for it)", initPID)
	}
	if got := r.callAs(init, nrGetpid); got != 1 {
		t.Errorf("init's getpid = %d, want 1", got)
	}
	if got := r.callAs(init, nrGetppid); got != 0 {
		t.Errorf("init's getppid = %d, want 0 (its parent is outside)", got)
	}
	if got := r.callAs(init, nrKill, uint64(p.PID), 0); got != -int64(syscall.ESRCH) {
		t.Errorf("kill of an outside pid from inside = %d, want ESRCH", got)
	}
	if got := r.callAs(init, nrFork); got != 2 {
		t.Errorf("init's first child = %d, want 2", got)
	}
	kid := r.newestThread(init)
	if got := r.callAs(kid, nrGetppid); got != 1 {
		t.Errorf("the child's getppid = %d, want 1", got)
	}
	if got := r.callAs(kid, nrKill, 1, sigTerm); got != 0 {
		t.Errorf("kill(1, SIGTERM) from inside = %d", got)
	}
	if got := r.callAs(init, nrGetpid); got != 1 {
		t.Errorf("init after a default-handled SIGTERM from inside = %d (it should drop it)", got)
	}
	var global int
	for _, pid := range r.sys.Pids() {
		if pr, ok := r.sys.Process(pid); ok && pr.PPID == int(initPID) {
			global = pid
		}
	}
	if global == 0 {
		t.Fatal("the child is not in the global table")
	}
	r.nu.Inject(proc.Request{TID: init, Nr: 231}) // init ends: the namespace goes with it
	if !r.gone(global) {
		t.Errorf("the child outlived its namespace's init")
	}
}

func TestClone3NewPID(t *testing.T) {
	r, p := mountRig(t)
	args := make([]byte, 64)
	binary.LittleEndian.PutUint64(args[0:], newPID)
	binary.LittleEndian.PutUint64(args[32:], sigChld)
	r.put(p, scratch+512, args)
	pid := r.call(p, nrClone3, scratch+512, 64)
	if pid <= 0 {
		t.Fatalf("clone3 = %d", pid)
	}
	kid := r.newestThread(p.TID())
	if got := r.callAs(kid, nrGetpid); got != 1 {
		t.Errorf("clone3's child in its new namespace: getpid = %d", got)
	}
	if got := r.call(p, nrClone3, scratch+512, 32); got != -int64(syscall.EINVAL) {
		t.Errorf("clone3 with a short struct = %d", got)
	}
	big := make([]byte, 96)
	big[90] = 1
	r.put(p, scratch+1024, big)
	if got := r.call(p, nrClone3, scratch+1024, 96); got != -int64(syscall.E2BIG) {
		t.Errorf("clone3 with unknown bytes set = %d, want E2BIG", got)
	}
}

func TestWaitInPidNamespace(t *testing.T) { // the waiter's answer is the child's number there
	r, p := mountRig(t)
	r.call(p, nrUnshare, newPID)
	r.call(p, nrFork)
	init := r.newestThread(p.TID())
	if got := r.callAs(init, nrFork); got != 2 {
		t.Fatalf("init's child = %d", got)
	}
	kid := r.newestThread(init)
	r.nu.Inject(proc.Request{TID: kid, Nr: 231})
	if got := r.callAs(init, 61, 2, 0, 0, 0); got != 2 { // wait4(2)
		t.Errorf("wait4(2) in the namespace = %d, want 2", got)
	}
}

// BUG-0136: a parent ignoring SIGCHLD leaves no zombie, and wait4 says ECHILD.
func TestBUG0136IgnoredSIGCHLDReapsAtOnce(t *testing.T) {
	r, p := mountRig(t)
	act := make([]byte, 32)
	binary.LittleEndian.PutUint64(act, 1) // SIG_IGN
	r.put(p, scratch+512, act)
	if e := r.call(p, 13, sigChld, scratch+512, 0, 8); e != 0 { // rt_sigaction(SIGCHLD, SIG_IGN)
		t.Fatalf("rt_sigaction = %d", e)
	}
	kid := r.call(p, nrFork)
	kt := r.newestThread(p.TID())
	r.nu.Inject(proc.Request{TID: kt, Nr: 231})
	if !r.gone(int(kid)) {
		t.Fatalf("the child did not end")
	}
	if pr, ok := r.sys.Process(int(kid)); ok {
		t.Errorf("the child is still in the table, state %c (a zombie nobody will reap)", pr.State)
	}
	if got := r.call(p, 61, ^uint64(0), 0, 0, 0); got != -int64(syscall.ECHILD) { // wait4(-1)
		t.Errorf("wait4 after an ignored child = %d, want ECHILD", got)
	}
}
