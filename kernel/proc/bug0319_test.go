package proc_test

// bug0319_test.go - BUG-0319 (W58-S08): waits with a time. A stop does not
// give a sleep its whole time again, a futex wait with a time ends with
// EINTR after a handler, times near LONG_MAX are for ever, the wall clock
// moves the waits for its times and no others; rt_sigsuspend that ran
// again kept the wrong mask; a process that ended is there for kill until
// it is waited for. And BUG-0320: the AVX registers over a handler.

import (
	"syscall"
	"testing"
	"time"

	"burrow/kernel/proc"
)

func (r *rig) timespec(p *proc.Process, va uint64, sec, nsec int64) uint64 {
	b := make([]byte, 16)
	le.PutUint64(b, uint64(sec))
	le.PutUint64(b[8:], uint64(nsec))
	r.put(p, va, b)
	return va
}

func TestBUG0319StoppedSleepKeepsItsEnd(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	regs := r.running(p)
	regs.RIP = 0x400262
	r.nu.SetRegs(p.TID(), regs)
	args := [6]uint64{r.timespec(p, scratch, 0, 400e6)}
	start := time.Now()
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: 35, Args: args})
	time.Sleep(250 * time.Millisecond)
	r.sys.Kill(int64(p.PID), 19) // SIGSTOP
	time.Sleep(20 * time.Millisecond)
	r.sys.Kill(int64(p.PID), 18) // SIGCONT
	if n := r.await(p.TID()); n != 35 || r.nu.Snapshot(p.TID()).RIP != 0x400260 {
		t.Fatalf("after the stop: %d at %#x, want nanosleep again", n, r.nu.Snapshot(p.TID()).RIP)
	}
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: 35, Args: args}) // as the thread does
	if n := r.await(p.TID()); n != 0 {
		t.Errorf("nanosleep = %d", n)
	}
	if d := time.Since(start); d < 390*time.Millisecond || d > 580*time.Millisecond {
		t.Errorf("a sleep of 400 ms with a stop at 250 took %v", d)
	}
}

func TestBUG0319TimedFutexWaitIsNotRestarted(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	r.install(p, sigUSR1, saRestart)
	regs := r.running(p)
	regs.RIP = 0x400262
	r.nu.SetRegs(p.TID(), regs)
	r.put(p, scratch+64, make([]byte, 4))
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: nrFutex, Args: [6]uint64{scratch + 64, 0, 0, r.timespec(p, scratch, 60, 0)}})
	time.Sleep(20 * time.Millisecond)
	r.sys.Kill(int64(p.PID), sigUSR1)
	r.await(p.TID())
	uc := make([]byte, 304)
	p.Mem().CopyIn(r.nu.Snapshot(p.TID()).Regs.RDX, uc)
	if rax := int64(le.Uint64(uc[40+13*8:])); rax != -int64(syscall.EINTR) {
		t.Errorf("a timed FUTEX_WAIT after a handler goes on with rax %d, want EINTR", rax)
	}
}

func TestBUG0319VeryLongTimes(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	const long = 1<<63 - 1
	r.put(p, scratch+64, make([]byte, 4))
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: nrFutex, Args: [6]uint64{scratch + 64, 0, 0, r.timespec(p, scratch, long, 0)}})
	select {
	case v := <-r.nu.Thread(p.TID()).Replies:
		t.Errorf("a wait of LONG_MAX seconds ended at once: %d", v)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestBUG0319WallClockTimers(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	r.sys.SetClock(func(time.Time) {}) // the clock "set" to what it was: only the waits start anew
	fd := uint64(r.call(p, 283, 0, 0)) // timerfd_create(CLOCK_REALTIME)
	r.timespec(p, scratch, 0, 0)
	at := time.Now().Add(150 * time.Millisecond)
	r.timespec(p, scratch+16, at.Unix(), int64(at.Nanosecond()))
	if e := r.call(p, 286, fd, 1, scratch, 0); e != 0 {
		t.Fatalf("timerfd_settime = %d", e)
	}
	if e := r.call(p, 227, 0, r.timespec(p, scratch+64, time.Now().Unix(), 0)); e != 0 {
		t.Fatalf("clock_settime = %d", e)
	}
	if n := r.call(p, 0, fd, scratch+128, 8); n != 8 {
		t.Errorf("read of the timer = %d", n)
	}
	if early := time.Until(at); early > 0 {
		t.Errorf("it expired %v early", early)
	}
	// a clock_nanosleep until a time that the clock is then set past
	at = time.Now().Add(100 * time.Millisecond)
	if e := r.call(p, 230, 0, 1, r.timespec(p, scratch, at.Unix(), int64(at.Nanosecond())), 0); e != 0 || time.Until(at) > 0 {
		t.Errorf("clock_nanosleep(TIMER_ABSTIME) = %d, %v early", e, time.Until(at))
	}
}

func TestBUG0319SigsuspendKeepsTheMaskBeforeIt(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	r.install(p, sigUSR1, 0)
	set := make([]byte, 8)
	const both = 1<<(sigUSR1-1) | 1<<(28-1) // and SIGWINCH, ignored by default
	le.PutUint64(set, both)
	r.put(p, scratch+512, set)
	r.call(p, 14, 0, scratch+512, 0, 8)
	r.sys.Kill(int64(p.PID), 28) // pending when the call starts
	regs := r.running(p)
	regs.RIP = 0x400262
	r.nu.SetRegs(p.TID(), regs)
	args := [6]uint64{scratch + 600, 8} // an empty mask
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: 130, Args: args})
	if n := r.await(p.TID()); n != 130 {
		t.Fatalf("rt_sigsuspend over an ignored signal = %d, want it to run again", n)
	}
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: 130, Args: args})
	time.Sleep(10 * time.Millisecond)
	r.sys.Kill(int64(p.PID), sigUSR1)
	r.await(p.TID())
	uc := make([]byte, 304)
	p.Mem().CopyIn(r.nu.Snapshot(p.TID()).Regs.RDX, uc)
	if m := le.Uint64(uc[296:]); m != both {
		t.Errorf("the handler returns to mask %#x, want %#x", m, uint64(both))
	}
}

func TestBUG0319KillFindsAZombie(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	pid := uint64(r.call(p, 57))
	kid := r.newestThread(p.TID())
	fd := uint64(r.call(p, 434, pid, 0))
	r.nu.Inject(proc.Request{TID: kid, Nr: 231})
	r.waitFor(func() bool { return r.nu.Thread(kid) == nil || r.nu.KillCalls(kid) > 0 })
	time.Sleep(20 * time.Millisecond)
	if e := r.call(p, 62, pid, 0); e != 0 {
		t.Errorf("kill(0) of a child not waited for = %d", e)
	}
	if e := r.call(p, 424, fd, 0, 0, 0); e != 0 {
		t.Errorf("pidfd_send_signal to it = %d", e)
	}
	r.call(p, 61, pid, 0, 0, 0)
	if e := r.call(p, 62, pid, 0); e != -int64(syscall.ESRCH) {
		t.Errorf("kill after the wait = %d, want ESRCH", e)
	}
	if e := r.call(p, 424, fd, 0, 0, 0); e != -int64(syscall.ESRCH) {
		t.Errorf("pidfd_send_signal after the wait = %d, want ESRCH", e)
	}
	if e := r.call(p, 229, uint64(0xFFFFFFFF^(9999<<3)&^7)|2, 0); e != -int64(syscall.EINVAL) {
		t.Errorf("clock_getres of no process's CPU clock = %d, want EINVAL", e)
	}
}

func TestBUG0320HandlerKeepsAVX(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	r.install(p, sigUSR1, 0)
	r.running(p)
	th := r.nu.Thread(p.TID())
	var x [proc.XStateBytes]byte
	x[0] = 7                                  // XSTATE_BV: x87, SSE, AVX
	x[64], x[proc.XStateBytes-1] = 0xAA, 0x55 // ymm0 and ymm15, upper halves
	r.nu.XState(p.TID(), &x, true)
	r.sys.Kill(int64(p.PID), sigUSR1)
	r.waitFor(func() bool { return r.nu.Snapshot(p.TID()).RIP == handlerVA })
	r.nu.XState(p.TID(), &[proc.XStateBytes]byte{}, true) // vzeroupper
	h := r.nu.Snapshot(p.TID()).Regs
	h.RIP, h.RSP = restorerVA, h.RSP+8
	r.nu.SetRegs(p.TID(), h)
	r.call(p, 15)
	var back [proc.XStateBytes]byte
	r.nu.XState(p.TID(), &back, false)
	if back != x {
		t.Errorf("ymm0 and ymm15 after the handler: %#x %#x, want what it interrupted", back[64], back[proc.XStateBytes-1])
	}
	_ = th
}
