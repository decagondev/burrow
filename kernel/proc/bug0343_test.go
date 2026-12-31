package proc_test

// bug0343_test.go - BUG-0343: a clone under way while another thread ends
// the process started its thread after the exit had listed the threads to
// kill. Nobody ended that thread, and the nucleus would not free the memory
// it ran in (EBUSY). A fork at that moment gave its child to a process that
// had already handed its children on.

import (
	"testing"
	"time"

	"burrow/kernel/proc"
)

// midway has a second thread of p make call nr and holds it where it has
// read its registers, until the function returned is called.
func (r *rig) midway(p *proc.Process, nr uint64, args [6]uint64) (goOn func()) {
	r.t.Helper()
	_, nt := r.spawnThread(p, scratch+0x800, 0, 0, 0)
	in, out := make(chan struct{}), make(chan struct{})
	r.nu.HoldRegs(func(tid uint64) {
		if tid == nt {
			close(in)
			<-out
		}
	})
	r.nu.Inject(proc.Request{TID: nt, Nr: nr, Args: args})
	select {
	case <-in:
	case <-time.After(2 * time.Second):
		r.t.Fatal("the call never read its registers")
	}
	return func() { close(out); time.Sleep(20 * time.Millisecond) }
}

// exits ends p by its main thread and stops the exit at its first kill.
func (r *rig) exits(p *proc.Process) (goOn func()) {
	r.t.Helper()
	in, out := make(chan struct{}, 8), make(chan struct{})
	r.nu.HoldKill(func(uint64) { in <- struct{}{}; <-out })
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: 231, Args: [6]uint64{3}})
	select {
	case <-in:
	case <-time.After(2 * time.Second):
		r.t.Fatal("the exit killed nothing")
	}
	return func() { close(out) }
}

func TestBUG0343CloneWhileTheProcessEnds(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	as := p.Mem().Space()
	clone := r.midway(p, 56, [6]uint64{threadFlags, scratch + 0x900})
	exit := r.exits(p)
	clone()
	exit()
	if st, _ := wait(t, p); st != 3 {
		t.Errorf("exit status %d, want 3", st)
	}
	r.destroyed(as)
	if n := r.nu.FramesInUse(); n != 0 {
		t.Errorf("%d frames lost", n)
	}
}

func TestBUG0343ForkWhileTheProcessEnds(t *testing.T) {
	for _, nr := range []uint64{57, 58} { // fork, vfork
		r := newRig(t)
		p := r.spawn()
		fork := r.midway(p, nr, [6]uint64{})
		r.exits(p)()
		if st, _ := wait(t, p); st != 3 {
			t.Errorf("exit status %d, want 3", st)
		}
		time.Sleep(20 * time.Millisecond)
		fork()
		if n := r.nu.FramesInUse(); n != 0 {
			t.Errorf("call %d: %d frames lost", nr, n)
		}
	}
}
