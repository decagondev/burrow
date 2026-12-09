package proc_test

// posixtimer_test.go - W46-S03: POSIX timers. timer_create numbers timers
// from 0 and, with no sigevent, signals SIGALRM with the id as the value;
// an expiry arrives with SI_TIMER, the id and sigev_value; expiries while
// the signal is pending count overruns; gettime, delete, and the refusals
// (CPU and alarm clocks, a bad notify, a deleted id). BUG-0181: a
// signalfd's ssi_status is at byte 40, as Linux's struct signalfd_siginfo.

import (
	"encoding/binary"
	"syscall"
	"testing"
	"time"

	"burrow/kernel/proc"
)

const (
	nrTimerCreate, nrTimerSettime, nrTimerGettime, nrTimerGetoverrun, nrTimerDelete = 222, 223, 224, 225, 226
	nrSignalfd4, nrRtSigprocmask                                                    = 289, 14
	sigAlrm, sigUsr1                                                                = 14, 10
	siTimerCode                                                                     = -2
)

// timerSignalfd blocks sigs and returns a non-blocking signalfd for them.
func timerSignalfd(t *testing.T, r *rig, p *proc.Process, sigs ...int) uint64 {
	var mask uint64
	for _, s := range sigs {
		mask |= 1 << (s - 1)
	}
	b := make([]byte, 8)
	binary.LittleEndian.PutUint64(b, mask)
	r.put(p, scratch, b)
	if e := r.call(p, nrRtSigprocmask, 0, scratch, 0, 8); e != 0 {
		t.Fatalf("rt_sigprocmask = %d", e)
	}
	fd := r.call(p, nrSignalfd4, ^uint64(0), scratch, 8, 0o4000) // SFD_NONBLOCK
	if fd < 0 {
		t.Fatalf("signalfd4 = %d", fd)
	}
	return uint64(fd)
}

// readSiginfo waits up to a second for one struct signalfd_siginfo.
func readSiginfo(t *testing.T, r *rig, p *proc.Process, fd uint64) []byte {
	buf := uint64(scratch + 8192)
	for i := 0; i < 200; i++ {
		if n := r.call(p, 0, fd, buf, 128); n == 128 {
			return read(p, buf, 128)
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("no signal arrived on the signalfd")
	return nil
}

func itimerspec(r *rig, p *proc.Process, va uint64, interval, value time.Duration) uint64 {
	b := make([]byte, 32)
	for i, d := range []time.Duration{interval, value} {
		binary.LittleEndian.PutUint64(b[16*i:], uint64(d/time.Second))
		binary.LittleEndian.PutUint64(b[16*i+8:], uint64(d%time.Second))
	}
	r.put(p, va, b)
	return va
}

func TestPosixTimerSignalsWithItsID(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	fd := timerSignalfd(t, r, p, sigAlrm)
	for want := uint32(0); want < 2; want++ {
		if e := r.call(p, nrTimerCreate, 1, 0, scratch+100); e != 0 { // CLOCK_MONOTONIC, no sigevent
			t.Fatalf("timer_create = %d", e)
		}
		if id := le.Uint32(read(p, scratch+100, 4)); id != want {
			t.Errorf("timer id %d, want %d (lowest free from 0)", id, want)
		}
	}
	if e := r.call(p, nrTimerSettime, 1, 0, itimerspec(r, p, scratch+200, 0, 10*time.Millisecond), 0); e != 0 {
		t.Fatalf("timer_settime = %d", e)
	}
	si := readSiginfo(t, r, p, fd)
	if signo, code := le.Uint32(si[0:]), int32(le.Uint32(si[8:])); signo != sigAlrm || code != siTimerCode {
		t.Errorf("signal %d code %d, want SIGALRM and SI_TIMER", signo, code)
	}
	if tid, val := le.Uint32(si[24:]), le.Uint64(si[48:]); tid != 1 || val != 1 {
		t.Errorf("ssi_tid %d ssi_ptr %d, want timer 1 with its id as the value", tid, val)
	}
	if e := r.call(p, nrTimerGettime, 1, scratch+300); e != 0 || le.Uint64(read(p, scratch+316, 8)) != 0 ||
		le.Uint64(read(p, scratch+324, 8)) != 0 {
		t.Errorf("a one-shot timer after its expiry: gettime %d, value %x", e, read(p, scratch+316, 16))
	}
	if e := r.call(p, nrTimerDelete, 1); e != 0 {
		t.Errorf("timer_delete = %d", e)
	}
	if e := r.call(p, nrTimerSettime, 1, 0, scratch+200, 0); e != -int64(syscall.EINVAL) {
		t.Errorf("settime of a deleted timer = %d, want EINVAL", e)
	}
	if e := r.call(p, nrTimerCreate, 1, 0, scratch+100); e != 0 || le.Uint32(read(p, scratch+100, 4)) != 1 {
		t.Errorf("a new timer takes the freed id 1: %d, %d", e, le.Uint32(read(p, scratch+100, 4)))
	}
}

func TestPosixTimerOverrunsAndValue(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	fd := timerSignalfd(t, r, p, sigUsr1)
	ev := make([]byte, 64)
	binary.LittleEndian.PutUint64(ev[0:], 0x1234) // sigev_value
	binary.LittleEndian.PutUint32(ev[8:], sigUsr1)
	binary.LittleEndian.PutUint32(ev[12:], 0) // SIGEV_SIGNAL
	r.put(p, scratch+400, ev)
	if e := r.call(p, nrTimerCreate, 0, scratch+400, scratch+100); e != 0 { // CLOCK_REALTIME
		t.Fatalf("timer_create = %d", e)
	}
	id := uint64(le.Uint32(read(p, scratch+100, 4)))
	if e := r.call(p, nrTimerSettime, id, 0, itimerspec(r, p, scratch+200, 2*time.Millisecond, 2*time.Millisecond), 0); e != 0 {
		t.Fatalf("timer_settime = %d", e)
	}
	time.Sleep(40 * time.Millisecond) // blocked: one signal pending, the rest overruns
	si := readSiginfo(t, r, p, fd)
	if v, over := le.Uint64(si[48:]), le.Uint32(si[32:]); v != 0x1234 || over == 0 {
		t.Errorf("ssi_ptr %#x ssi_overrun %d, want 0x1234 and some overruns", v, over)
	}
	if n := r.call(p, nrTimerGetoverrun, id); n <= 0 {
		t.Errorf("timer_getoverrun = %d, want > 0", n)
	}
	if e := r.call(p, nrTimerGettime, id, scratch+300); e != 0 || le.Uint64(read(p, scratch+308, 8)) != uint64(2*time.Millisecond) {
		t.Errorf("gettime %d: interval %d ns, want 2 ms", e, le.Uint64(read(p, scratch+308, 8)))
	}
	old := uint64(scratch + 500)
	if e := r.call(p, nrTimerSettime, id, 0, itimerspec(r, p, scratch+200, 0, 0), old); e != 0 {
		t.Errorf("disarm = %d", e)
	}
	if le.Uint64(read(p, old+8, 8)) != uint64(2*time.Millisecond) {
		t.Errorf("the old interval reported %d ns, want 2 ms", le.Uint64(read(p, old+8, 8)))
	}
}

func TestPosixTimerRefusals(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	for _, c := range []struct {
		clock uint64
		want  syscall.Errno
	}{{2, syscall.EINVAL}, {3, syscall.EINVAL}, {8, syscall.EPERM}, {9, syscall.EPERM}, {10, syscall.EINVAL}, {99, syscall.EINVAL}} {
		if e := r.call(p, nrTimerCreate, c.clock, 0, scratch+100); e != -int64(c.want) {
			t.Errorf("timer_create on clock %d = %d, want %v", c.clock, e, c.want)
		}
	}
	ev := make([]byte, 64)
	binary.LittleEndian.PutUint32(ev[8:], sigUsr1)
	binary.LittleEndian.PutUint32(ev[12:], 7) // no such notify
	r.put(p, scratch+400, ev)
	if e := r.call(p, nrTimerCreate, 1, scratch+400, scratch+100); e != -int64(syscall.EINVAL) {
		t.Errorf("a bad sigev_notify = %d, want EINVAL", e)
	}
	binary.LittleEndian.PutUint32(ev[8:], 65) // past SIGRTMAX
	binary.LittleEndian.PutUint32(ev[12:], 0)
	r.put(p, scratch+400, ev)
	if e := r.call(p, nrTimerCreate, 1, scratch+400, scratch+100); e != -int64(syscall.EINVAL) {
		t.Errorf("signal 65 = %d, want EINVAL", e)
	}
	if e := r.call(p, nrTimerGetoverrun, 5); e != -int64(syscall.EINVAL) {
		t.Errorf("getoverrun of no timer = %d, want EINVAL", e)
	}
}

// BUG-0181: SIGCHLD read from a signalfd carries the exit status at
// ssi_status (byte 40); Burrow wrote it at 48, ssi_ptr.
func TestBUG0181SignalfdStatus(t *testing.T) {
	r, p := mountRig(t)
	fd := timerSignalfd(t, r, p, sigChld)
	kid := r.call(p, nrFork)
	r.nu.Inject(proc.Request{TID: r.newestThread(p.TID()), Nr: nrExitGroup, Args: [6]uint64{7}})
	if !r.gone(int(kid)) {
		t.Fatal("the child did not end")
	}
	si := readSiginfo(t, r, p, fd)
	if signo, status, ptr := le.Uint32(si[0:]), le.Uint32(si[40:]), le.Uint64(si[48:]); signo != sigChld || status != 7 || ptr != 0 {
		t.Errorf("signal %d ssi_status %d ssi_ptr %d, want SIGCHLD, 7 and 0", signo, status, ptr)
	}
}
