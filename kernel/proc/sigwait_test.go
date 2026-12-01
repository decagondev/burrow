package proc_test

import (
	"syscall"
	"testing"
	"time"

	"burrow/kernel/proc"
)

// The calls CPython's census found (W29-S01): rt_sigpending,
// rt_sigtimedwait, clock_nanosleep, pidfd_open, flock and the xattr calls.

func (r *rig) blockSignals(p *proc.Process, mask uint64) {
	set := make([]byte, 8)
	le.PutUint64(set, mask)
	r.put(p, scratch+512, set)
	if e := r.call(p, 14, 0, scratch+512, 0, 8); e != 0 { // SIG_BLOCK
		r.t.Fatalf("rt_sigprocmask = %d", e)
	}
}

// putTimespec stages a timespec at va.
func (r *rig) putTimespec(p *proc.Process, va uint64, d time.Duration) {
	b := make([]byte, 16)
	le.PutUint64(b[0:], uint64(d/time.Second))
	le.PutUint64(b[8:], uint64(d%time.Second))
	r.put(p, va, b)
}

// A blocked signal is pending (rt_sigpending) until rt_sigtimedwait takes
// it, with its sender in the siginfo; no handler runs.
func TestSigtimedwaitTakesAPendingSignal(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	r.install(p, sigUSR1, 0)
	r.blockSignals(p, 1<<(sigUSR1-1))
	r.running(p)
	r.call(p, 62, uint64(p.PID), sigUSR1) // kill: the siginfo names the sender
	if e := r.call(p, 127, scratch, 8); e != 0 || le.Uint64(read(p, scratch, 8)) != 1<<(sigUSR1-1) {
		t.Fatalf("rt_sigpending = %d, set %#x", e, le.Uint64(read(p, scratch, 8)))
	}
	if sig := r.call(p, 128, scratch+512, scratch+1024, 0, 8); sig != sigUSR1 {
		t.Fatalf("rt_sigtimedwait = %d, want %d", sig, sigUSR1)
	}
	si := read(p, scratch+1024, 24)
	if le.Uint32(si[0:]) != sigUSR1 || le.Uint32(si[16:]) != uint32(p.PID) {
		t.Errorf("siginfo: signo %d pid %d", le.Uint32(si[0:]), le.Uint32(si[16:]))
	}
	if r.nu.Snapshot(p.TID()).RIP == handlerVA {
		t.Error("the handler ran for a signal rt_sigtimedwait took")
	}
	r.call(p, 127, scratch, 8)
	if set := le.Uint64(read(p, scratch, 8)); set != 0 {
		t.Errorf("still pending after the wait: %#x", set)
	}
	if e := r.call(p, 128, scratch+512, 0, 0, 16); e != -int64(syscall.EINVAL) {
		t.Errorf("a 16-byte sigset = %d, want EINVAL", e)
	}
}

// A wait with a timeout ends with EAGAIN; a signal of the set that arrives
// while it waits ends it, although the thread blocks that signal.
func TestSigtimedwaitTimesOutOrWakes(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	r.blockSignals(p, 1<<(sigUSR1-1))
	r.putTimespec(p, scratch+768, 20*time.Millisecond)
	start := time.Now()
	if e := r.call(p, 128, scratch+512, 0, scratch+768, 8); e != -int64(syscall.EAGAIN) || time.Since(start) < 20*time.Millisecond {
		t.Errorf("timeout: %d after %v, want EAGAIN after 20ms", e, time.Since(start))
	}
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: 128, Args: [6]uint64{scratch + 512, 0, 0, 8}})
	time.Sleep(10 * time.Millisecond)
	r.sys.Kill(int64(p.PID), sigUSR1)
	if sig := r.await(p.TID()); sig != sigUSR1 {
		t.Errorf("woken wait = %d, want %d", sig, sigUSR1)
	}
}

// clock_nanosleep sleeps an interval or until a time on the clock; an
// interrupted interval leaves its remainder.
func TestClockNanosleep(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	r.putTimespec(p, scratch, 20*time.Millisecond)
	start := time.Now()
	if e := r.call(p, 230, 1, 0, scratch, 0); e != 0 || time.Since(start) < 20*time.Millisecond {
		t.Errorf("relative: %d after %v", e, time.Since(start))
	}
	r.call(p, 228, 1, scratch+64) // CLOCK_MONOTONIC now
	now := time.Duration(le.Uint64(read(p, scratch+64, 8)))*time.Second + time.Duration(le.Uint64(read(p, scratch+72, 8)))
	r.putTimespec(p, scratch, now+20*time.Millisecond)
	start = time.Now()
	if e := r.call(p, 230, 1, 1, scratch, 0); e != 0 || time.Since(start) < 15*time.Millisecond {
		t.Errorf("TIMER_ABSTIME: %d after %v", e, time.Since(start))
	}
	for _, c := range []struct{ clock, flags uint64 }{{1, 2}, {3, 0}, {10, 0}} {
		if e := r.call(p, 230, c.clock, c.flags, scratch, 0); e != -int64(syscall.EINVAL) {
			t.Errorf("clock %d flags %d = %d, want EINVAL", c.clock, c.flags, e)
		}
	}
	if e := r.call(p, 230, 2, 0, scratch, 0); e != -int64(syscall.EOPNOTSUPP) {
		t.Errorf("CLOCK_PROCESS_CPUTIME_ID = %d, want EOPNOTSUPP", e)
	}
	r.install(p, sigUSR1, 0)
	r.running(p)
	r.putTimespec(p, scratch, 10*time.Second)
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: 230, Args: [6]uint64{1, 0, scratch, scratch + 128}})
	time.Sleep(10 * time.Millisecond)
	r.sys.Kill(int64(p.PID), sigUSR1)
	r.await(p.TID())
	if left := le.Uint64(read(p, scratch+128, 8)); left < 9 || left > 10 {
		t.Errorf("remainder %d s, want 9", left)
	}
}

// A pidfd polls readable once its process has exited; it reads EINVAL.
func TestPidfd(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	child := r.call(p, 57) // fork
	kid := r.newestThread(p.TID())
	fd := r.call(p, 434, uint64(child), 0)
	if fd < 0 {
		t.Fatalf("pidfd_open = %d", fd)
	}
	pfd := make([]byte, 8)
	le.PutUint32(pfd[0:], uint32(fd))
	le.PutUint16(pfd[4:], 1) // POLLIN
	r.put(p, scratch, pfd)
	if n := r.call(p, 7, scratch, 1, 0); n != 0 {
		t.Errorf("poll before the exit = %d, want 0", n)
	}
	r.nu.Inject(proc.Request{TID: kid, Nr: 231, Args: [6]uint64{3}})
	if n := r.call(p, 7, scratch, 1, 2000); n != 1 || le.Uint16(read(p, scratch+6, 2))&1 == 0 {
		t.Errorf("poll after the exit = %d, revents %#x", n, le.Uint16(read(p, scratch+6, 2)))
	}
	if e := r.call(p, 0, uint64(fd), scratch+64, 8); e != -int64(syscall.EINVAL) {
		t.Errorf("read = %d, want EINVAL", e)
	}
	if e := r.call(p, 434, 99999, 0); e != -int64(syscall.ESRCH) {
		t.Errorf("no such process = %d, want ESRCH", e)
	}
	if e := r.call(p, 434, uint64(child), 1); e != -int64(syscall.EINVAL) {
		t.Errorf("bad flags = %d, want EINVAL", e)
	}
	if e := r.call(p, 72, uint64(fd), 1); e != 1 { // F_GETFD: close-on-exec
		t.Errorf("F_GETFD = %d, want FD_CLOEXEC", e)
	}
}

// flock grants every valid request (locks are not kept, as fcntl's); no
// file system has extended attributes.
func TestFlockAndXattrs(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	r.call(p, 22, scratch) // pipe: 3 and 4
	for _, op := range []uint64{1, 2, 8, 1 | 4, 2 | 4} {
		if e := r.call(p, 73, 3, op); e != 0 {
			t.Errorf("flock(%d) = %d", op, e)
		}
	}
	if e := r.call(p, 73, 3, 3); e != -int64(syscall.EINVAL) {
		t.Errorf("flock(SH|EX) = %d, want EINVAL", e)
	}
	if e := r.call(p, 73, 99, 1); e != -int64(syscall.EBADF) {
		t.Errorf("flock on a bad fd = %d, want EBADF", e)
	}
	r.put(p, scratch, []byte("/bin/prog\x00"))
	if e := r.call(p, 194, scratch, scratch+64, 64); e != 0 { // W41-S02: Linux's empty list
		t.Errorf("listxattr = %d, want 0 where nothing keeps attributes", e)
	}
	if e := r.call(p, 196, 99, scratch+64, 64); e != -int64(syscall.EBADF) {
		t.Errorf("flistxattr on a bad fd = %d, want EBADF", e)
	}
}
