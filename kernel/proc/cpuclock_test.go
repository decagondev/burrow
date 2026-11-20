package proc_test

// cpuclock_test.go - W29-S03: the CPU-time clocks read CPU time, not the
// monotonic clock: the caller's process and thread, and the clock ids
// clock_getcpuclockid and pthread_getcpuclockid make.

import (
	"syscall"
	"testing"
	"time"
)

func TestCPUTimeClocks(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	r.nu.SetTimes(p.TID(), 1500*time.Millisecond, 250*time.Millisecond)
	buf := uint64(scratch + 4096)
	clock := func(id uint64) (time.Duration, int64) {
		e := r.call(p, 228, id, buf)
		sec, nsec := le.Uint64(read(p, buf, 8)), le.Uint64(read(p, buf+8, 8))
		return time.Duration(sec)*time.Second + time.Duration(nsec), e
	}
	pid := uint64(p.PID)
	for _, c := range []struct {
		name string
		id   uint64
		want time.Duration
	}{
		{"CLOCK_PROCESS_CPUTIME_ID", 2, 1750 * time.Millisecond},
		{"CLOCK_THREAD_CPUTIME_ID", 3, 1750 * time.Millisecond},
		{"clock_getcpuclockid(self)", cpuClockID(int32(pid), 2), 1750 * time.Millisecond},
		{"its VIRT kind", cpuClockID(int32(pid), 1), 1500 * time.Millisecond},
		{"pthread_getcpuclockid(main)", cpuClockID(int32(pid), 6), 1750 * time.Millisecond},
		{"pid 0 (the caller)", cpuClockID(0, 2), 1750 * time.Millisecond},
	} {
		if d, e := clock(c.id); e != 0 || d != c.want {
			t.Errorf("%s: %v (%d), want %v", c.name, d, e, c.want)
		}
	}
	if _, e := clock(cpuClockID(999, 2)); e != -int64(syscall.EINVAL) {
		t.Errorf("the clock of no process = %d, want EINVAL", e)
	}
	if _, e := clock(cpuClockID(999, 6)); e != -int64(syscall.EINVAL) {
		t.Errorf("the clock of no thread = %d, want EINVAL", e)
	}
	if e := r.call(p, 229, 2, buf); e != 0 { // clock_getres
		t.Errorf("clock_getres(CLOCK_PROCESS_CPUTIME_ID) = %d", e)
	}
}

// cpuClockID is the clock id musl makes for process (low 2) or thread (low 6) id.
func cpuClockID(id, low int32) uint64 { return uint64(uint32((-id-1)*8 + low)) }
