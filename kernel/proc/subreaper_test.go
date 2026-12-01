package proc_test

// subreaper_test.go - W41-S05 and BUG-0137: a subreaper adopts a grandchild whose
// parent exits (conmon and burrow-oci create's init), and without one the
// orphan goes to init as before; PR_GET_CHILD_SUBREAPER reads the flag.

import (
	"encoding/binary"
	"testing"
	"time"

	"burrow/kernel/proc"
)

const prSetChildSubreaper, prGetChildSubreaper = 36, 37

// parentOf waits for pid's parent to become want.
func (r *rig) parentOf(pid, want int) int {
	got := -1
	for i := 0; i < 200; i++ {
		if pr, ok := r.sys.Process(pid); ok {
			if got = pr.PPID; got == want {
				return got
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	return got
}

func orphanUnder(t *testing.T, subreaper bool) (want, got int) {
	r, p := mountRig(t)
	if subreaper {
		if e := r.call(p, nrPrctl, prSetChildSubreaper, 1); e != 0 {
			t.Fatalf("PR_SET_CHILD_SUBREAPER = %d", e)
		}
		r.put(p, scratch, make([]byte, 4))
		if e := r.call(p, nrPrctl, prGetChildSubreaper, scratch); e != 0 {
			t.Fatalf("PR_GET_CHILD_SUBREAPER = %d", e)
		}
		b := make([]byte, 4)
		p.Mem().CopyIn(scratch, b)
		if v := binary.LittleEndian.Uint32(b); v != 1 {
			t.Errorf("PR_GET_CHILD_SUBREAPER read %d, want 1", v)
		}
	}
	mid := r.call(p, nrFork)
	midT := r.newestThread(p.TID())
	grand := r.callAs(midT, nrFork)
	r.newestThread(midT)
	r.nu.Inject(proc.Request{TID: midT, Nr: nrExit}) // the middle one exits: its child is an orphan
	if !r.gone(int(mid)) {
		t.Fatal("the middle process did not end")
	}
	want = 1
	if subreaper {
		want = p.PID
	}
	return want, r.parentOf(int(grand), want)
}

func TestSubreaperAdoptsOrphans(t *testing.T) {
	if want, got := orphanUnder(t, true); got != want {
		t.Errorf("the orphan's parent = %d, want the subreaper %d", got, want)
	}
}

func TestOrphanWithoutSubreaperGoesToInit(t *testing.T) {
	if want, got := orphanUnder(t, false); got != want {
		t.Errorf("the orphan's parent = %d, want init %d", got, want)
	}
}

// A subreaper that adopts a child already ended gets SIGCHLD for it, as
// Linux's reparent_leader sends (conmon waits through a signalfd).
func TestSubreaperHearsAnAdoptedZombie(t *testing.T) {
	r, p := mountRig(t)
	r.call(p, nrPrctl, prSetChildSubreaper, 1)
	set := make([]byte, 8)
	binary.LittleEndian.PutUint64(set, 1<<(sigChld-1))
	r.put(p, scratch, set)
	if e := r.call(p, 14, 0, scratch, 0, 8); e != 0 { // rt_sigprocmask(SIG_BLOCK, {SIGCHLD})
		t.Fatalf("rt_sigprocmask = %d", e)
	}
	mid := r.call(p, nrFork)
	midT := r.newestThread(p.TID())
	grand := r.callAs(midT, nrFork)
	grandT := r.newestThread(midT)
	r.nu.Inject(proc.Request{TID: grandT, Nr: nrExit}) // the grandchild ends first: mid's zombie
	if !r.gone(int(grand)) {
		t.Fatal("the grandchild did not end")
	}
	r.nu.Inject(proc.Request{TID: midT, Nr: nrExit})
	if !r.gone(int(mid)) {
		t.Fatal("the middle process did not end")
	}
	if got := r.parentOf(int(grand), p.PID); got != p.PID {
		t.Fatalf("the zombie's parent = %d, want the subreaper %d", got, p.PID)
	}
	b := make([]byte, 8)
	for i := 0; i < 200; i++ { // the exit sends its signals after it leaves the table
		r.call(p, 127, scratch+64, 8) // rt_sigpending
		p.Mem().CopyIn(scratch+64, b)
		if binary.LittleEndian.Uint64(b)&(1<<(sigChld-1)) != 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Errorf("no SIGCHLD pending for the adopted zombie (pending %#x)", binary.LittleEndian.Uint64(b))
}

// BUG-0137: SIGCHLD left at SIG_DFL (ignored by default) but blocked stays
// pending, as Linux's sig_ignored keeps it; conmon reads it from a signalfd.
func TestBUG0137BlockedDefaultIgnoredStaysPending(t *testing.T) {
	r, p := mountRig(t)
	set := make([]byte, 8)
	binary.LittleEndian.PutUint64(set, 1<<(sigChld-1))
	r.put(p, scratch, set)
	r.call(p, 14, 0, scratch, 0, 8) // rt_sigprocmask(SIG_BLOCK, {SIGCHLD})
	kid := r.call(p, nrFork)
	r.nu.Inject(proc.Request{TID: r.newestThread(p.TID()), Nr: nrExit})
	if !r.gone(int(kid)) {
		t.Fatal("the child did not end")
	}
	b := make([]byte, 8)
	for i := 0; i < 200; i++ {
		r.call(p, 127, scratch+64, 8) // rt_sigpending
		p.Mem().CopyIn(scratch+64, b)
		if binary.LittleEndian.Uint64(b)&(1<<(sigChld-1)) != 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Error("a blocked SIGCHLD at SIG_DFL was dropped")
}
