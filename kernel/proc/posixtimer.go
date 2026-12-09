package proc

// posixtimer.go - POSIX per-process timers (W46-S03: coreutils' timeout
// arms one before it falls back to alarm): timer_create, timer_settime,
// timer_gettime, timer_getoverrun and timer_delete on the wall clocks
// (CLOCK_REALTIME, _MONOTONIC, _BOOTTIME, _TAI). A timer signals the
// process (SIGEV_SIGNAL; SIGEV_THREAD is the same to the kernel, as on
// Linux), one of its threads (SIGEV_THREAD_ID, musl's SIGEV_THREAD helper)
// or nobody (SIGEV_NONE), with si_code SI_TIMER, the timer's id and its
// sigev_value. As on Linux a timer's signal is never queued twice: an
// expiry while it is still pending counts an overrun instead, which the
// delivered siginfo and timer_getoverrun report. Ids are the lowest free
// from 0; a fork's child has no timers, execve and exit delete them. Never
// takes a CPU-time clock (EINVAL: not served yet) or an alarm clock (EPERM
// without CAP_WAKE_ALARM, which nothing here holds). An absolute
// CLOCK_REALTIME expiry is not moved by a later clock_settime.
// Docs: docs/02-architecture/POSIX_COVERAGE.md, WAVE-46-bash-gnu.md (S03).

import (
	"encoding/binary"
	"syscall"
	"time"
)

const (
	sigevSignal    = 0
	sigevNone      = 1
	sigevThread    = 2
	sigevThreadID  = 4
	siTimer        = -2 // si_code
	sigeventLen    = 64
	itimerspecLen  = 32 // {timespec interval, value}
	maxPosixTimers = 4096
)

// ptimer is one POSIX timer; p.mu guards it.
type ptimer struct {
	id       int32
	clock    uint64
	notify   int
	signo    int
	value    uint64 // sigev_value
	tid      int    // SIGEV_THREAD_ID: the kernel's number of the thread
	t        *time.Timer
	due      time.Time // zero: disarmed
	interval time.Duration
	overrun  int32 // the last delivered expiry's overruns
	gen      int   // bumped by every settime and delete: a stale fire does nothing
}

func timespecDur(b []byte) (time.Duration, bool) {
	sec, nsec := int64(binary.LittleEndian.Uint64(b)), int64(binary.LittleEndian.Uint64(b[8:]))
	if sec < 0 || nsec < 0 || nsec >= 1e9 {
		return 0, false
	}
	return time.Duration(sec)*time.Second + time.Duration(nsec), true
}

func putTimespecDur(b []byte, d time.Duration) {
	binary.LittleEndian.PutUint64(b, uint64(d/time.Second))
	binary.LittleEndian.PutUint64(b[8:], uint64(d%time.Second))
}

// timer_create(clock, sevp, timerid).
func sysTimerCreateFn(t *Thread, a [6]uint64) (int64, bool) {
	p := t.p
	clock := a[0]
	switch {
	case clock == clockRealtimeAlarm || clock == clockBoottimeAlarm:
		return ok(-int64(syscall.EPERM))
	case isCPUClock(clock) || !validClock(clock) || clock == clockRealtimeCoarse || clock == 6: // 6: MONOTONIC_COARSE
		return ok(-int64(syscall.EINVAL))
	}
	pt := &ptimer{clock: clock, notify: sigevSignal, signo: sigALRM}
	valueIsID := true
	if a[1] != 0 {
		b := make([]byte, sigeventLen)
		if err := p.mem.CopyIn(a[1], b); err != nil {
			return ok(errno(err))
		}
		pt.value, valueIsID = binary.LittleEndian.Uint64(b), false
		pt.signo = int(int32(binary.LittleEndian.Uint32(b[8:])))
		pt.notify = int(int32(binary.LittleEndian.Uint32(b[12:])))
		switch pt.notify {
		case sigevNone:
		case sigevSignal, sigevThread, sigevSignal | sigevThreadID:
			if pt.signo < 1 || pt.signo > nSig {
				return ok(-int64(syscall.EINVAL))
			}
			if pt.notify == sigevThread {
				pt.notify = sigevSignal
			}
			if pt.notify == sigevThreadID {
				if pt.tid = p.threadByOuter(int(int32(binary.LittleEndian.Uint32(b[16:])))); pt.tid == 0 {
					return ok(-int64(syscall.EINVAL))
				}
			}
		default:
			return ok(-int64(syscall.EINVAL))
		}
	}
	p.mu.Lock()
	if len(p.ptimers) >= maxPosixTimers {
		p.mu.Unlock()
		return ok(-int64(syscall.EAGAIN))
	}
	if p.ptimers == nil {
		p.ptimers = map[int32]*ptimer{}
	}
	for p.ptimers[pt.id] != nil {
		pt.id++
	}
	if valueIsID {
		pt.value = uint64(pt.id)
	}
	p.ptimers[pt.id] = pt
	p.mu.Unlock()
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], uint32(pt.id))
	if err := p.mem.CopyOut(a[2], b[:]); err != nil {
		p.deleteTimer(pt.id)
		return ok(errno(err))
	}
	return ok(0)
}

// threadByOuter is the kernel's number of p's thread the caller names tid (0: none).
func (p *Process) threadByOuter(tid int) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	for k, th := range p.threads {
		if !th.exited && p.out(k) == tid {
			return k
		}
	}
	return 0
}

// timerLeft is what is left of pt's current round (p.mu held).
func timerLeft(pt *ptimer) time.Duration {
	if pt.due.IsZero() {
		return 0
	}
	return max(time.Until(pt.due), time.Nanosecond) // still armed: never report 0
}

// timer_settime(id, flags, new, old).
func sysTimerSettimeFn(p *Process, a [6]uint64) (int64, bool) {
	b := make([]byte, itimerspecLen)
	if err := p.mem.CopyIn(a[2], b); err != nil {
		return ok(errno(err))
	}
	interval, ok1 := timespecDur(b[0:])
	value, ok2 := timespecDur(b[16:])
	if !ok1 || !ok2 || a[1]&^timerAbstime != 0 {
		return ok(-int64(syscall.EINVAL))
	}
	p.mu.Lock()
	pt := p.ptimers[int32(a[0])]
	if pt == nil || p.exited {
		p.mu.Unlock()
		return ok(-int64(syscall.EINVAL))
	}
	oldValue, oldInterval := timerLeft(pt), pt.interval
	if a[1]&timerAbstime != 0 && value > 0 {
		value = max(value-clockNow(pt.clock), time.Nanosecond) // already past: fires now
	}
	pt.disarm()
	pt.interval = interval
	if value > 0 {
		pt.arm(p, value)
	}
	p.mu.Unlock()
	if a[3] != 0 {
		putTimespecDur(b[0:], oldInterval)
		putTimespecDur(b[16:], oldValue)
		return ok(errno(p.mem.CopyOut(a[3], b)))
	}
	return ok(0)
}

func (pt *ptimer) disarm() {
	pt.gen++
	if pt.t != nil {
		pt.t.Stop()
		pt.t = nil
	}
	pt.due = time.Time{}
}

// arm starts pt's next expiry after d (p.mu held).
func (pt *ptimer) arm(p *Process, d time.Duration) {
	gen := pt.gen
	pt.due = time.Now().Add(d)
	pt.t = time.AfterFunc(d, func() { p.timerFire(pt, gen) })
}

// timerFire is pt's expiry: its signal, or an overrun when that is still
// pending; then the next round when periodic.
func (p *Process) timerFire(pt *ptimer, gen int) {
	p.mu.Lock()
	if p.exited || pt.gen != gen || p.ptimers[pt.id] != pt {
		p.mu.Unlock()
		return
	}
	pt.t, pt.due = nil, time.Time{}
	if pt.interval > 0 {
		pt.arm(p, pt.interval)
	}
	if pt.notify == sigevNone {
		p.mu.Unlock()
		return
	}
	target := p.threads[pt.tid]
	pending, info := p.pending, p.info[:]
	if pt.notify&sigevThreadID != 0 && target != nil && !target.exited {
		pending, info = target.pending, target.info[:]
	} else {
		target = nil
	}
	if pending&bit(pt.signo) != 0 && info[pt.signo].code == siTimer && info[pt.signo].timerID == pt.id {
		if info[pt.signo].overrun < 1<<31-1 { // DELAYTIMER_MAX
			info[pt.signo].overrun++
		}
		pt.overrun = info[pt.signo].overrun
		p.mu.Unlock()
		return
	}
	pt.overrun = 0
	si := sigInfo{signo: int32(pt.signo), code: siTimer, timerID: pt.id, value: pt.value}
	p.mu.Unlock()
	if target != nil {
		target.send(pt.signo, si)
	} else {
		p.send(pt.signo, si)
	}
}

// timer_gettime(id, cur).
func sysTimerGettimeFn(p *Process, a [6]uint64) (int64, bool) {
	p.mu.Lock()
	pt := p.ptimers[int32(a[0])]
	if pt == nil {
		p.mu.Unlock()
		return ok(-int64(syscall.EINVAL))
	}
	b := make([]byte, itimerspecLen)
	putTimespecDur(b[0:], pt.interval)
	putTimespecDur(b[16:], timerLeft(pt))
	p.mu.Unlock()
	return ok(errno(p.mem.CopyOut(a[1], b)))
}

// timer_getoverrun(id).
func sysTimerGetoverrunFn(p *Process, a [6]uint64) (int64, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if pt := p.ptimers[int32(a[0])]; pt != nil {
		return ok(int64(pt.overrun))
	}
	return ok(-int64(syscall.EINVAL))
}

// timer_delete(id).
func sysTimerDeleteFn(p *Process, a [6]uint64) (int64, bool) {
	if !p.deleteTimer(int32(a[0])) {
		return ok(-int64(syscall.EINVAL))
	}
	return ok(0)
}

func (p *Process) deleteTimer(id int32) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	pt := p.ptimers[id]
	if pt == nil {
		return false
	}
	pt.disarm()
	delete(p.ptimers, id)
	return true
}

// deleteTimersLocked is execve's and exit's: every timer gone (p.mu held).
func (p *Process) deleteTimersLocked() {
	for _, pt := range p.ptimers {
		pt.disarm()
	}
	p.ptimers = nil
}

func init() {
	ttable[222] = sysTimerCreateFn
	for nr, h := range map[uint64]handler{223: sysTimerSettimeFn, 224: sysTimerGettimeFn,
		225: sysTimerGetoverrunFn, 226: sysTimerDeleteFn} {
		table[nr] = h
	}
}
