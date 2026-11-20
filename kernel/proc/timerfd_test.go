package proc_test

// timerfd_test.go - W29-S03: a timerfd counts expirations (a late read
// gets all it missed), reads EAGAIN with O_NONBLOCK before the first,
// reports its interval and what is left, takes an absolute time, and
// refuses bad flags and other files.

import (
	"encoding/binary"
	"syscall"
	"testing"
	"time"
)

func TestTimerfd(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	fd := r.call(p, 283, 1, 0o4000) // timerfd_create(CLOCK_MONOTONIC, TFD_NONBLOCK)
	if fd < 0 {
		t.Fatalf("timerfd_create = %d", fd)
	}
	buf := uint64(scratch + 4096)
	if e := r.call(p, 0, uint64(fd), buf, 8); e != -int64(syscall.EAGAIN) {
		t.Errorf("a read before the first expiration = %d, want EAGAIN", e)
	}
	spec := func(interval, value time.Duration) uint64 {
		b := make([]byte, 32)
		for i, d := range []time.Duration{interval, value} {
			binary.LittleEndian.PutUint64(b[16*i:], uint64(d/time.Second))
			binary.LittleEndian.PutUint64(b[16*i+8:], uint64(d%time.Second))
		}
		r.put(p, scratch+5000, b)
		return scratch + 5000
	}
	if e := r.call(p, 286, uint64(fd), 0, spec(10*time.Millisecond, 20*time.Millisecond), 0); e != 0 {
		t.Fatalf("timerfd_settime = %d", e)
	}
	if e := r.call(p, 287, uint64(fd), buf); e != 0 { // gettime
		t.Fatalf("timerfd_gettime = %d", e)
	}
	if iv := le.Uint64(read(p, buf+8, 8)); iv != uint64(10*time.Millisecond) {
		t.Errorf("interval %d ns, want 10 ms", iv)
	}
	if left := le.Uint64(read(p, buf+24, 8)); left == 0 || left > uint64(20*time.Millisecond) {
		t.Errorf("%d ns left, want up to 20 ms", left)
	}
	time.Sleep(55 * time.Millisecond)
	if n := r.call(p, 0, uint64(fd), buf, 8); n != 8 {
		t.Fatalf("read after 55 ms = %d", n)
	}
	if ticks := le.Uint64(read(p, buf, 8)); ticks < 3 {
		t.Errorf("%d expirations after 55 ms of a 20 ms + 10 ms timer, want at least 3", ticks)
	}
	if e := r.call(p, 286, uint64(fd), 1, spec(0, time.Nanosecond), 0); e != 0 { // TFD_TIMER_ABSTIME, long past
		t.Fatalf("an absolute time = %d", e)
	}
	if n := r.call(p, 0, uint64(fd), buf, 8); n != 8 || le.Uint64(read(p, buf, 8)) != 1 {
		t.Errorf("a time in the past expires once: %d, %d", n, le.Uint64(read(p, buf, 8)))
	}
	if e := r.call(p, 286, uint64(fd), 4, spec(0, 0), 0); e != -int64(syscall.EINVAL) {
		t.Errorf("settime with a bad flag = %d", e)
	}
	if e := r.call(p, 283, 1, 1); e != -int64(syscall.EINVAL) {
		t.Errorf("create with a bad flag = %d", e)
	}
	if r.call(p, 22, scratch+6000) != 0 { // pipe
		t.Fatal("pipe")
	}
	if e := r.call(p, 287, uint64(le.Uint32(read(p, scratch+6000, 4))), buf); e != -int64(syscall.EINVAL) {
		t.Errorf("gettime of a pipe = %d, want EINVAL", e)
	}
}
