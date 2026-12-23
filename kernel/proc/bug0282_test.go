package proc_test

// bug0282_test.go - BUG-0282: a thread that ends by itself is off its
// process's list before the nucleus has let it go; a process that ends, or
// runs another program, in between must wait for it, or the nucleus refuses
// to free the memory (EBUSY) and all of it is lost.

import (
	"errors"
	"syscall"
	"testing"
	"time"

	"burrow/kernel/proc"
)

// leaving starts the exit of a second thread of p and holds it where the
// nucleus still has it, until the function it returns is called.
func (r *rig) leaving(p *proc.Process) (letGo func()) {
	r.t.Helper()
	_, nt := r.spawnThread(p, scratch+0x800, 0, 0, 0)
	in, out := make(chan struct{}), make(chan struct{})
	r.nu.HoldKill(func(tid uint64) {
		if tid == nt {
			close(in)
			<-out
		}
	})
	r.nu.Inject(proc.Request{TID: nt, Nr: 60})
	select {
	case <-in:
	case <-time.After(2 * time.Second):
		r.t.Fatal("the thread's exit did not kill it")
	}
	return func() { close(out) }
}

// destroyed: space as has been given back, so nothing is left to destroy.
func (r *rig) destroyed(as uint64) {
	r.t.Helper()
	if err := r.nu.DestroySpace(as); !errors.Is(err, syscall.EBADF) {
		r.t.Errorf("the old space is still there (%v)", err)
	}
}

func TestBug0282ExitWaitsForALeavingThread(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	as := p.Mem().Space()
	letGo := r.leaving(p)
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: 231, Args: [6]uint64{3}})
	time.Sleep(20 * time.Millisecond)
	letGo()
	if st, _ := wait(t, p); st != 3 {
		t.Errorf("exit status %d, want 3", st)
	}
	r.destroyed(as)
	if n := r.nu.FramesInUse(); n != 0 {
		t.Errorf("%d frames lost", n)
	}
}

func TestBug0282ExecveWaitsForALeavingThread(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	as := p.Mem().Space()
	path := r.str(p, scratch, "/bin/prog")
	letGo := r.leaving(p)
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: 59, Args: [6]uint64{path}})
	time.Sleep(20 * time.Millisecond)
	letGo()
	if e := r.await(p.TID()); e != 0 {
		t.Fatalf("execve = %d", e)
	}
	r.destroyed(as)
}
