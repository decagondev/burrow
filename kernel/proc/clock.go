package proc

// clock.go - the clocks user programs read (W14-S04): clock_gettime,
// clock_getres, gettimeofday and time; and sleeping on them (W29-S01:
// clock_nanosleep, and nanosleep through it). The realtime clocks are wall time:
// the RTC driver sets the nucleus's wall clock at boot, and the Go
// runtime's time.Now reads it. Every other clock counts from boot. Root
// sets the wall clock in setclock.go (W37-S05). Docs:
// POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"syscall"
	"time"
	_ "unsafe" // go:linkname
)

const (
	clockRealtime       = 0
	clockMonotonic      = 1
	clockRealtimeCoarse = 5
	clockRealtimeAlarm  = 8
	clockSGICycle       = 10 // gone from Linux: -EINVAL
	clockTAI            = 11
)

var bootTime = time.Now()

// nanotime is the runtime's monotonic clock: on Burrow the nucleus's, from
// its time_init, which is also what the vDSO counts (W25-S02), so a
// program reads the same clock with and without a system call.
//
//go:linkname nanotime runtime.nanotime
func nanotime() int64

func validClock(id uint64) bool { return id <= clockTAI && id != clockSGICycle }

// clockNow is clock id's reading: since the epoch for the realtime clocks,
// since the nucleus's clock started (boot) for the rest.
func clockNow(id uint64) time.Duration {
	switch id {
	case clockRealtime, clockRealtimeCoarse, clockRealtimeAlarm, clockTAI:
		return time.Duration(time.Now().UnixNano())
	}
	return time.Duration(nanotime())
}

// putTime writes {seconds, d's remainder in unit} at va (a timespec or timeval).
func (p *Process) putTime(va uint64, d, unit time.Duration) int64 {
	var b [16]byte
	binary.LittleEndian.PutUint64(b[0:], uint64(d/time.Second))
	binary.LittleEndian.PutUint64(b[8:], uint64(d%time.Second/unit))
	return errno(p.mem.CopyOut(va, b[:]))
}

// clock_gettime(clock, tp): a CPU-time clock reads the caller's (or a named
// process's or thread's) CPU time (cpuclock.go), every other clock its time.
func sysClockGettimeFn(t *Thread, a [6]uint64) (int64, bool) {
	if isCPUClock(a[0]) {
		d, e := t.cpuClock(a[0])
		if e < 0 {
			return ok(e)
		}
		return ok(t.p.putTime(a[1], d, time.Nanosecond))
	}
	if !validClock(a[0]) {
		return ok(-int64(syscall.EINVAL))
	}
	return ok(t.p.putTime(a[1], clockNow(a[0]), time.Nanosecond))
}

// clock_getres: every clock reads the TSC, to the nanosecond.
func sysClockGetresFn(t *Thread, a [6]uint64) (int64, bool) {
	p := t.p
	if isCPUClock(a[0]) { // BUG-0319: of a process that is there (clock_getcpuclockid asks so)
		if _, e := t.cpuClock(a[0]); e < 0 {
			return ok(e)
		}
	} else if !validClock(a[0]) {
		return ok(-int64(syscall.EINVAL))
	}
	if a[1] == 0 {
		return ok(0)
	}
	return ok(p.putTime(a[1], time.Nanosecond, time.Nanosecond))
}

// gettimeofday(tv, tz): the timezone, if asked for, is UTC.
func sysGettimeofdayFn(p *Process, a [6]uint64) (int64, bool) {
	if a[0] != 0 {
		if e := p.putTime(a[0], clockNow(clockRealtime), time.Microsecond); e < 0 {
			return ok(e)
		}
	}
	if a[1] != 0 {
		return ok(errno(p.mem.CopyOut(a[1], make([]byte, 8)))) // struct timezone {0, 0}
	}
	return ok(0)
}

// time(t): seconds since the epoch, also stored at t unless it is NULL.
func sysTimeFn(p *Process, a [6]uint64) (int64, bool) {
	sec := int64(clockNow(clockRealtime) / time.Second)
	if a[0] != 0 {
		var b [8]byte
		binary.LittleEndian.PutUint64(b[:], uint64(sec))
		if err := p.mem.CopyOut(a[0], b[:]); err != nil {
			return ok(errno(err))
		}
	}
	return ok(sec)
}

const (
	clockProcessCPU = 2 // CPU-time clocks: no sleeping on them here
	clockThreadCPU  = 3
	timerAbstime    = 1 // clock_nanosleep's flag: req is a time on the clock, not an interval
)

// clock_nanosleep(clock, flags, req, rem) (W29-S01: CPython's time.sleep).
func sysClockNanosleepFn(t *Thread, a [6]uint64) (int64, bool) {
	switch {
	case a[0] == clockProcessCPU:
		return ok(-int64(syscall.EOPNOTSUPP))
	case !validClock(a[0]) || a[0] == clockThreadCPU || a[1]&^timerAbstime != 0:
		return ok(-int64(syscall.EINVAL))
	}
	return ok(t.clockSleep(230, a, a[0], a[1], a[2], a[3]))
}

// clockSleep sleeps for the timespec at reqVA on clock, or until that time
// with TIMER_ABSTIME; a signal ends it with EINTR, and then an interval's
// remainder goes to remVA (0: not wanted).
func (t *Thread) clockSleep(nr uint64, a [6]uint64, clock, flags, reqVA, remVA uint64) int64 {
	p := t.p
	d, e := p.readTimespec(reqVA)
	if e < 0 {
		return e
	}
	abs := flags&timerAbstime != 0
	if abs {
		return t.sleepUntil(clock, d)
	}
	d = t.timeLeft(nr, a, d)
	start := nanotime()
	var r int64
	if d > 0 && d <= shortSleep { // W41-S10, BUG-0143: no 1 ms tick for a few microseconds
		r = t.shortSleepFor(d)
	} else {
		r = t.sleep(max(d, 0))
	}
	if r == -int64(syscall.EINTR) && remVA != 0 {
		left := max(d-time.Duration(nanotime()-start), 0)
		if e := p.putTime(remVA, left, time.Nanosecond); e < 0 {
			return e
		}
	}
	return r
}

// sleepUntil sleeps until clock reads at; setting the wall clock moves a
// sleep that waits for one of its times (BUG-0319).
func (t *Thread) sleepUntil(clock uint64, at time.Duration) int64 {
	for {
		moved := clockMoved()
		d := at - clockNow(clock)
		if d <= 0 {
			return 0
		}
		if d <= shortSleep {
			return t.shortSleepFor(d)
		}
		tm := time.NewTimer(d)
		select {
		case <-tm.C:
			return 0
		case <-t.cancel():
			tm.Stop()
			return -int64(syscall.EINTR)
		case <-moved:
			tm.Stop()
		}
	}
}

func init() {
	for nr, h := range map[uint64]handler{
		96: sysGettimeofdayFn, 201: sysTimeFn,
	} {
		table[nr] = h
	}
	ttable[229] = sysClockGetresFn
	ttable[230] = sysClockNanosleepFn
	ttable[sysClockGettime] = sysClockGettimeFn // W29-S03: CPU-time clocks need the caller
}
