package proc

// cpuclock.go - the CPU-time clocks (W29-S03): CLOCK_PROCESS_CPUTIME_ID and
// CLOCK_THREAD_CPUTIME_ID read the caller's process's and thread's CPU time
// (cputime.go, counted by the nucleus since W23-S02), and so do the clock
// ids clock_getcpuclockid and pthread_getcpuclockid make for a process or a
// thread: (~id)<<3 | kind, bit 2 for a thread, kind 0 (PROF: user and
// system), 1 (VIRT: user) or 2 (SCHED: user and system), id 0 the caller.
// Until W29 both clocks read the monotonic clock, so a sleep counted as
// CPU time (CPython's test_time). A thread's clock is the caller's own
// process's threads only, as Linux. Never waits.
// Docs: docs/02-architecture/POSIX_COVERAGE.md.

import (
	"syscall"
	"time"
)

const (
	cpuClockThread = 4 // a clock id's bit: a thread's, not a process's
	cpuClockVirt   = 1 // kind: user time only
	cpuClockKinds  = 3 // the kind bits; 3 is no kind
)

// isCPUClock says whether id names a CPU-time clock (this function never
// checks that its process or thread exists).
func isCPUClock(id uint64) bool {
	c := int32(id)
	return c == clockProcessCPU || c == clockThreadCPU || c < 0 && c&cpuClockKinds != cpuClockKinds
}

// cpuClock reads CPU-time clock id for the caller t: its time, or a
// negative errno (EINVAL for a process or thread that is not there).
func (t *Thread) cpuClock(id uint64) (time.Duration, int64) {
	c := int32(id)
	switch c {
	case clockProcessCPU:
		return t.p.cpu().total(), 0
	case clockThreadCPU:
		return t.times().total(), 0
	}
	who, kind := int(^(c >> 3)), c&cpuClockKinds
	var ct cpuTimes
	if c&cpuClockThread != 0 {
		th := t
		if who != 0 {
			if who = t.p.in(who); who == 0 { // W39-S03: the caller's number
				return 0, -int64(syscall.EINVAL)
			}
			t.p.mu.Lock()
			th = t.p.threads[who]
			t.p.mu.Unlock()
		}
		if th == nil {
			return 0, -int64(syscall.EINVAL)
		}
		ct = th.times()
	} else {
		p, s := t.p, t.p.sys
		if who != 0 {
			if who = p.in(who); who == 0 { // W39-S03
				return 0, -int64(syscall.EINVAL)
			}
		}
		if who != 0 && who != p.PID {
			s.mu.Lock()
			p = s.byPID[who]
			s.mu.Unlock()
		}
		if p == nil {
			return 0, -int64(syscall.EINVAL)
		}
		ct = p.cpu()
	}
	if kind == cpuClockVirt {
		return ct.user, 0
	}
	return ct.total(), 0
}

func (c cpuTimes) total() time.Duration { return c.user + c.sys }
