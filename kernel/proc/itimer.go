package proc

// itimer.go - interval timers (W16-S02: TinyX's scheduler runs on SIGALRM):
// setitimer, getitimer and alarm. ITIMER_REAL counts wall time and sends
// SIGALRM, again every interval when one is set; a Go timer does the
// waiting. ITIMER_VIRTUAL counts the process's user time and sends
// SIGVTALRM, ITIMER_PROF its user and system time and sends SIGPROF
// (W29-S03: the nucleus has counted CPU time since W23-S02; until then they
// were kept and never fired): while one is armed a goroutine reads the
// process's CPU time every cpuTimerTick. As on Linux, timers survive
// execve, a fork's child starts with none, and exit stops them.
// Docs: docs/02-architecture/POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"syscall"
	"time"
)

const (
	itimerReal    = 0
	itimerVirtual = 1
	itimerProf    = 2
	sigALRM       = 14
	sigVTALRM     = 26
	sigPROF       = 27
	cpuTimerTick  = 10 * time.Millisecond // how often an armed CPU timer looks at the time used
	itimervalLen  = 32                    // struct itimerval {timeval interval, value}
)

// itimer is one interval timer; p.mu guards it.
type itimer struct {
	t        *time.Timer // ITIMER_REAL only
	due      time.Time   // when it next fires; zero when disarmed
	interval time.Duration
	target   time.Duration // the CPU-time timers: the CPU time they fire at (0: disarmed)
}

// cpuNow is the CPU time timer which counts: user time, or user and system.
func cpuNow(which int, c cpuTimes) time.Duration {
	if which == itimerVirtual {
		return c.user
	}
	return c.total()
}

// arm sets p's timer which to fire after value, then every interval; it
// returns what was left of the old one (p.mu held; used is p's CPU time).
func (p *Process) arm(which int, value, interval time.Duration, used cpuTimes) (oldValue, oldInterval time.Duration) {
	it := &p.timers[which]
	oldInterval = it.interval
	if which != itimerReal {
		now := cpuNow(which, used)
		if it.target != 0 {
			oldValue = max(it.target-now, time.Microsecond)
		}
		it.target, it.interval = 0, interval
		if value > 0 {
			it.target = now + value
			if !p.cpuWatch {
				p.cpuWatch = true
				go p.watchCPU()
			}
		}
		return oldValue, oldInterval
	}
	if !it.due.IsZero() {
		oldValue = max(time.Until(it.due), time.Microsecond) // still armed: never report 0
	}
	if it.t != nil {
		it.t.Stop()
		it.t = nil
	}
	it.due, it.interval = time.Time{}, interval
	if value > 0 {
		it.due = time.Now().Add(value)
		it.t = time.AfterFunc(value, p.alarm)
	}
	return oldValue, oldInterval
}

// alarm is ITIMER_REAL firing: SIGALRM, and the next round when periodic.
func (p *Process) alarm() {
	p.mu.Lock()
	it := &p.timers[itimerReal]
	gone := p.exited
	if !gone && it.interval > 0 {
		it.due = time.Now().Add(it.interval)
		it.t = time.AfterFunc(it.interval, p.alarm)
	} else {
		it.due, it.t = time.Time{}, nil
	}
	p.mu.Unlock()
	if !gone {
		p.send(sigALRM, sigInfo{signo: sigALRM, code: siKernel})
	}
}

// watchCPU fires the CPU-time timers while either is armed.
func (p *Process) watchCPU() {
	for {
		time.Sleep(cpuTimerTick)
		used := p.cpu()
		var sigs []int
		p.mu.Lock()
		armed := false
		for which, sig := range map[int]int{itimerVirtual: sigVTALRM, itimerProf: sigPROF} {
			it := &p.timers[which]
			if it.target == 0 {
				continue
			}
			if now := cpuNow(which, used); now >= it.target {
				sigs = append(sigs, sig)
				it.target = 0
				if it.interval > 0 {
					it.target = now + it.interval
				}
			}
			armed = armed || it.target != 0
		}
		done := p.exited || !armed
		if done {
			p.cpuWatch = false
		}
		p.mu.Unlock()
		for _, sig := range sigs {
			p.send(sig, sigInfo{signo: int32(sig), code: siKernel})
		}
		if done {
			return
		}
	}
}

// stopTimers is exit's: nothing fires for a dead process.
func (p *Process) stopTimers() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if t := p.timers[itimerReal].t; t != nil {
		t.Stop()
	}
	p.timers = [3]itimer{}
	p.deleteTimersLocked() // W46-S03: the POSIX timers too
}

func timeval(b []byte) (time.Duration, bool) {
	sec, usec := int64(binary.LittleEndian.Uint64(b)), int64(binary.LittleEndian.Uint64(b[8:]))
	if sec < 0 || usec < 0 || usec >= 1e6 {
		return 0, false
	}
	return time.Duration(sec)*time.Second + time.Duration(usec)*time.Microsecond, true
}

func putTimeval(b []byte, d time.Duration) {
	binary.LittleEndian.PutUint64(b, uint64(d/time.Second))
	binary.LittleEndian.PutUint64(b[8:], uint64(d%time.Second/time.Microsecond))
}

// remaining is what getitimer reports for which (p.mu held; used is p's CPU time).
func (p *Process) remaining(which int, used cpuTimes) (time.Duration, time.Duration) {
	it := p.timers[which]
	if which != itimerReal {
		if it.target == 0 {
			return 0, it.interval
		}
		return max(it.target-cpuNow(which, used), time.Microsecond), it.interval
	}
	if it.due.IsZero() {
		return 0, it.interval
	}
	return max(time.Until(it.due), time.Microsecond), it.interval
}

// setitimer(which, new, old).
func sysSetitimerFn(p *Process, a [6]uint64) (int64, bool) {
	which := int(a[0])
	if which < itimerReal || which > itimerProf {
		return ok(-int64(syscall.EINVAL))
	}
	var value, interval time.Duration
	if a[1] != 0 {
		b := make([]byte, itimervalLen)
		if err := p.mem.CopyIn(a[1], b); err != nil {
			return ok(errno(err))
		}
		var ok1, ok2 bool
		interval, ok1 = timeval(b[0:])
		value, ok2 = timeval(b[16:])
		if !ok1 || !ok2 {
			return ok(-int64(syscall.EINVAL))
		}
	}
	used := p.cpu()
	p.mu.Lock()
	oldValue, oldInterval := p.arm(which, value, interval, used)
	p.mu.Unlock()
	if a[2] != 0 {
		b := make([]byte, itimervalLen)
		putTimeval(b[0:], oldInterval)
		putTimeval(b[16:], oldValue)
		return ok(errno(p.mem.CopyOut(a[2], b)))
	}
	return ok(0)
}

// getitimer(which, cur).
func sysGetitimerFn(p *Process, a [6]uint64) (int64, bool) {
	which := int(a[0])
	if which < itimerReal || which > itimerProf {
		return ok(-int64(syscall.EINVAL))
	}
	used := p.cpu()
	p.mu.Lock()
	value, interval := p.remaining(which, used)
	p.mu.Unlock()
	b := make([]byte, itimervalLen)
	putTimeval(b[0:], interval)
	putTimeval(b[16:], value)
	return ok(errno(p.mem.CopyOut(a[1], b)))
}

// alarm(seconds): ITIMER_REAL once; the seconds left on the old one, rounded.
func sysAlarmFn(p *Process, a [6]uint64) (int64, bool) {
	p.mu.Lock()
	oldValue, _ := p.arm(itimerReal, time.Duration(uint32(a[0]))*time.Second, 0, cpuTimes{})
	p.mu.Unlock()
	left := (oldValue + time.Second/2) / time.Second
	if left == 0 && oldValue > 0 {
		left = 1 // 0 would say there was none (BUG-0308)
	}
	return ok(int64(left))
}

func init() {
	for nr, h := range map[uint64]handler{38: sysSetitimerFn, 36: sysGetitimerFn, 37: sysAlarmFn} {
		table[nr] = h
	}
}
