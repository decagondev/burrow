package proc

// setclock.go - setting the wall clock (W37-S05, for busybox ntpd, PCI
// DSS 10.6): clock_settime(CLOCK_REALTIME) and settimeofday from root
// (euid 0: Burrow has no capabilities yet), each through the kernel's
// SetClock (the nucleus's wall clock and the vDSO's base move together).
// Every other clock cannot be set (EINVAL); a user gets EPERM; a timezone
// is accepted and ignored, as Linux keeps it only for FAT. Audit rules
// see these as any call (STIG's time-change key). This file never moves
// a clock that counts from boot. Docs: POSIX_COVERAGE.md,
// docs/04-plan/waves/WAVE-37-audit.md.

import (
	"encoding/binary"
	"sync"
	"syscall"
	"time"
)

var (
	setClockMu sync.Mutex            // the nucleus's wall clock has one writer at a time
	clockSet   = make(chan struct{}) // closed when it is next set; setClockMu guards it
)

// clockMoved is closed once the wall clock is set again: a wait for one of
// its times counts anew then (sleepUntil, timerfd.go; BUG-0319).
func clockMoved() <-chan struct{} {
	setClockMu.Lock()
	defer setClockMu.Unlock()
	return clockSet
}

// SetClock installs what moves the wall clock (nil: nobody may).
func (s *System) SetClock(f func(time.Time)) {
	s.mu.Lock()
	s.setClock = f
	s.mu.Unlock()
}

// moveClock sets the wall clock to t for p: 0, or -EPERM / -ENOSYS.
func (p *Process) moveClock(t time.Time) int64 {
	if c := p.Cred(); !c.capable(capSysTime) {
		return -int64(syscall.EPERM)
	}
	p.sys.mu.Lock()
	f := p.sys.setClock
	p.sys.mu.Unlock()
	if f == nil {
		return -int64(syscall.ENOSYS)
	}
	setClockMu.Lock()
	f(t)
	close(clockSet)
	clockSet = make(chan struct{})
	setClockMu.Unlock()
	rearmWallTimers()
	p.sys.log.Infof("clock set to %s by pid %d", t.UTC().Format(time.RFC3339), p.PID)
	return 0
}

// clock_settime(clock, ts).
func sysClockSettimeFn(p *Process, a [6]uint64) (int64, bool) {
	if a[0] != clockRealtime {
		return ok(-int64(syscall.EINVAL))
	}
	sec, nsec, e := p.readPair(a[1], 1e9)
	if e != 0 {
		return ok(e)
	}
	return ok(p.moveClock(time.Unix(sec, nsec)))
}

// settimeofday(tv, tz): a NULL tv changes nothing (only the timezone).
func sysSettimeofdayFn(p *Process, a [6]uint64) (int64, bool) {
	if a[0] == 0 {
		if c := p.Cred(); !c.capable(capSysTime) {
			return ok(-int64(syscall.EPERM))
		}
		return ok(0)
	}
	sec, usec, e := p.readPair(a[0], 1e6)
	if e != 0 {
		return ok(e)
	}
	return ok(p.moveClock(time.Unix(sec, usec*1000)))
}

// readPair reads a timespec or timeval at va: seconds and a part below
// limit (-EINVAL when negative or out of range).
func (p *Process) readPair(va uint64, limit int64) (int64, int64, int64) {
	var b [16]byte
	if err := p.mem.CopyIn(va, b[:]); err != nil {
		return 0, 0, errno(err)
	}
	sec, part := int64(binary.LittleEndian.Uint64(b[0:])), int64(binary.LittleEndian.Uint64(b[8:]))
	if sec < 0 || part < 0 || part >= limit {
		return 0, 0, -int64(syscall.EINVAL)
	}
	return sec, part, 0
}

func init() {
	table[227] = sysClockSettimeFn
	table[164] = sysSettimeofdayFn
}
