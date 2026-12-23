package proc_test

// quickfutex_test.go - W55-S03: the count of waiters the nucleus trusts is
// right after everything that puts a thread in a futex's queue or takes it
// out, and the nucleus answers no call that a tracer, a filter, promises,
// an audit rule or a second process in the memory may have a say in.

import (
	"syscall"
	"testing"
	"time"

	"burrow/kernel/audit"
	"burrow/kernel/proc"
	"burrow/kernel/proc/proctest"
)

const (
	fxWait, fxWake, fxCmpRequeue, fxWakeBitset = 128, 129, 132, 138 // private
	word1, word2                               = scratch + 0x100, scratch + 0x204
	nrFutex                                    = 202
)

func quickRig(t *testing.T) (*rig, *proctest.Quick, *proc.Process) {
	nu := proctest.NewQuick()
	r, _ := vfsRigOn(t, nu, nu.Fake)
	p := r.spawn()
	r.running(p)
	return r, nu, p
}

// sleep has thread nt wait at va, and comes back once it is counted.
func (r *rig) sleepAt(nu *proctest.Quick, p *proc.Process, nt, va, timeout uint64) {
	r.t.Helper()
	was := nu.Waiters(p.Mem().Space(), va)
	r.nu.Inject(proc.Request{TID: nt, Nr: nrFutex, Args: [6]uint64{va, fxWait, 0, timeout}})
	for i := 0; nu.Waiters(p.Mem().Space(), va) != was+1; i++ {
		if i > 1000 {
			r.t.Fatal("the waiter was not counted")
		}
		time.Sleep(time.Millisecond)
	}
	time.Sleep(10 * time.Millisecond) // counted before the word is read: let it queue
}

func TestQuickFutexCounts(t *testing.T) {
	r, nu, p := quickRig(t)
	as := p.Mem().Space()
	_, a := r.spawnThread(p, scratch+0x800, 0x7777000, scratch+16, scratch+24)
	_, b := r.spawnThread(p, scratch+0xc00, 0x7777000, scratch+32, scratch+40)
	want := func(what string, at1, at2 int) {
		t.Helper()
		if g1, g2 := nu.Waiters(as, word1), nu.Waiters(as, word2); g1 != at1 || g2 != at2 {
			t.Errorf("%s: %d and %d counted, want %d and %d", what, g1, g2, at1, at2)
		}
	}
	r.put(p, word1, make([]byte, 4))
	r.put(p, word2, make([]byte, 4))

	if e := r.call(p, nrFutex, word1, fxWait, 5); e != -int64(syscall.EAGAIN) {
		t.Fatalf("a changed word = %d", e)
	}
	want("a refused wait", 0, 0)
	if e := r.call(p, nrFutex, 0x10, fxWait, 5); e != -int64(syscall.EFAULT) || nu.Waiters(as, 0x10) != 0 {
		t.Errorf("a wait at no memory = %d, %d counted", e, nu.Waiters(as, 0x10))
	}

	r.sleepAt(nu, p, a, word1, 0)
	want("one asleep", 1, 0)
	if n := r.call(p, nrFutex, word1, fxWake, 1); n != 1 || r.await(a) != 0 {
		t.Errorf("woke %d", n)
	}
	want("woken", 0, 0)

	r.putTimespec(p, scratch+0x40, 30*time.Millisecond)
	r.sleepAt(nu, p, a, word1, scratch+0x40)
	if e := r.await(a); e != -int64(syscall.ETIMEDOUT) {
		t.Errorf("timed out = %d", e)
	}
	want("timed out", 0, 0)

	r.sleepAt(nu, p, a, word1, 0)
	r.sleepAt(nu, p, b, word1, 0)
	want("two asleep", 2, 0)
	if n := r.call(p, nrFutex, word1, fxCmpRequeue, 1, 9, word2, 0); n != 2 {
		t.Errorf("requeue = %d, want 2", n)
	}
	want("one woken, one moved", 0, 1)
	if n := r.call(p, nrFutex, word2, fxWake, 9); n != 1 {
		t.Errorf("the moved one: woke %d", n)
	}
	r.await(a)
	r.await(b)
	want("all awake", 0, 0)
	if e := r.call(p, nrFutex, word1, fxWakeBitset, 1, 0, 0, 0); e != -int64(syscall.EINVAL) {
		t.Errorf("a wake with no bits = %d, want EINVAL, as Linux", e)
	}
}

// Whatever may look at a futex call takes the nucleus's leave to answer.
func TestQuickFutexOnlyUnwatched(t *testing.T) {
	futexRefused := [][4]uint32{{0x20, 0, 0, 0}, {0x15, 0, 1, nrFutex}, {0x06, 0, 0, 0x00050000 | 99}, {0x06, 0, 0, 0x7fff0000}}
	getppidRefused := [][4]uint32{{0x20, 0, 0, 0}, {0x15, 0, 1, nrGetppid}, {0x06, 0, 0, 0x00050000 | 99}, {0x06, 0, 0, 0x7fff0000}}
	for _, c := range []struct {
		name  string
		watch func(r *rig, p *proc.Process)
		on    bool // still answered after the next call Go is asked for
	}{
		{"nothing", func(*rig, *proc.Process) {}, true},
		{"a filter on futex", func(r *rig, p *proc.Process) { r.installFilter(p, futexRefused) }, false},
		{"a filter on another call", func(r *rig, p *proc.Process) { r.installFilter(p, getppidRefused) }, true},
		{"promises with futex", func(r *rig, p *proc.Process) { r.call(p, nrPledge, r.str(p, scratch, "stdio"), 0) }, true},
		{"promises without", func(r *rig, p *proc.Process) { r.call(p, nrPledge, r.str(p, scratch, ""), 0) }, false},
		{"a tracer", func(r *rig, p *proc.Process) { r.pt(r.spawn(), ptSeize, uint64(p.PID), 0, 0) }, false},
		{"an audit rule", func(r *rig, _ *proc.Process) {
			l := audit.New(nil)
			r.sys.SetAudit(l)
			if _, err := l.Control("-a always,exit -S futex"); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"a second process in the memory", func(_ *rig, p *proc.Process) { p.Mem().Share() }, false},
	} {
		r, nu, p := quickRig(t)
		as := p.Mem().Space()
		if r.call(p, nrFutex, word1, fxWake, 1); !nu.FutexOn(as) {
			t.Fatalf("%s: not answered before", c.name)
		}
		c.watch(r, p)
		if !c.on && nu.FutexOn(as) {
			t.Errorf("%s: still answered at once after", c.name)
		}
		r.nu.Inject(proc.Request{TID: p.TID(), Nr: nrFutex, Args: [6]uint64{word1, fxWake, 1}})
		time.Sleep(20 * time.Millisecond)
		if nu.FutexOn(as) != c.on {
			t.Errorf("%s: answered by the nucleus = %v, want %v", c.name, !c.on, c.on)
		}
	}
}
