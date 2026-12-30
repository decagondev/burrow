package proc

// timerfd.go - timerfd_create, timerfd_settime, timerfd_gettime (W29-S03;
// CPython's os.timerfd_*): a timer as a file. It counts expirations: on a
// read, a poll or a gettime every period that has passed since it was due
// is counted, so a late reader learns how many it missed; a Go timer only
// wakes waiters when it is due. A read takes the count (8 bytes), waiting
// while it is 0; pollable, so epoll and O_NONBLOCK work. CLOCK_REALTIME,
// CLOCK_MONOTONIC and CLOCK_BOOTTIME (the _ALARM ones for root);
// TFD_TIMER_ABSTIME, and TFD_TIMER_CANCEL_ON_SET accepted (Burrow's wall
// setclock.go starts waits for its times anew). Docs: docs/02-architecture/POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"io/fs"
	"sync"
	"syscall"
	"time"
)

const (
	clockBoottime      = 7
	clockBoottimeAlarm = 9
	tfdTimerAbstime    = 1
	tfdCancelOnSet     = 2
	itimerspecBytes    = 32 // struct itimerspec {timespec interval, value}
)

type timerfd struct {
	mu       sync.Mutex
	clock    uint64
	wall     bool          // due is a time of the wall clock; else of nanotime (BUG-0319)
	due      time.Duration // that clock's reading at the next expiration; 0: disarmed
	interval time.Duration
	ticks    uint64 // expirations not read yet
	wake     *time.Timer
	changed  chan struct{}
}

// now is the clock t.due is a time of. Setting the wall clock moves only a
// timer set to one of its times (TFD_TIMER_ABSTIME), as on Linux.
func (t *timerfd) now() time.Duration {
	if t.wall {
		return clockNow(clockRealtime)
	}
	return time.Duration(nanotime())
}

// wallTimers are the timers waiting for a time of the wall clock: setting
// it (setclock.go) starts their waits anew. Its lock is taken under a
// timer's, never the other way round.
var wallTimers = struct {
	sync.Mutex
	armed map[*timerfd]struct{}
}{armed: map[*timerfd]struct{}{}}

func rearmWallTimers() {
	wallTimers.Lock()
	all := make([]*timerfd, 0, len(wallTimers.armed))
	for t := range wallTimers.armed {
		all = append(all, t)
	}
	wallTimers.Unlock()
	for _, t := range all {
		t.mu.Lock()
		t.armLocked()
		t.mu.Unlock()
	}
}

// countLocked moves due expirations into ticks (t.mu held).
func (t *timerfd) countLocked() {
	if t.due == 0 {
		return
	}
	now := t.now()
	if now < t.due {
		return
	}
	if t.interval == 0 {
		t.ticks++
		t.due = 0
		return
	}
	n := 1 + uint64((now-t.due)/t.interval)
	t.ticks += n
	t.due += time.Duration(n) * t.interval
	t.armLocked()
}

// armLocked starts the Go timer that wakes waiters at t.due (t.mu held).
func (t *timerfd) armLocked() {
	if t.wake != nil {
		t.wake.Stop()
		t.wake = nil
	}
	wallTimers.Lock()
	if t.wall && t.due != 0 {
		wallTimers.armed[t] = struct{}{}
	} else {
		delete(wallTimers.armed, t)
	}
	wallTimers.Unlock()
	if t.due == 0 {
		return
	}
	t.wake = time.AfterFunc(max(t.due-t.now(), 0), func() {
		t.mu.Lock()
		t.countLocked()
		if t.due != 0 && t.ticks == 0 { // the clock went back meanwhile
			t.armLocked()
		}
		close(t.changed)
		t.changed = make(chan struct{})
		t.mu.Unlock()
	})
}

func (t *timerfd) Read(b []byte) (int, error) { return t.ReadCancel(b, nil) }

func (t *timerfd) ReadCancel(b []byte, cancel <-chan struct{}) (int, error) {
	if len(b) < 8 {
		return 0, syscall.EINVAL
	}
	for {
		t.mu.Lock()
		t.countLocked()
		if t.ticks > 0 {
			binary.LittleEndian.PutUint64(b, t.ticks)
			t.ticks = 0
			t.mu.Unlock()
			return 8, nil
		}
		ch := t.changed
		t.mu.Unlock()
		select {
		case <-ch:
		case <-cancel:
			return 0, syscall.EINTR
		}
	}
}

func (t *timerfd) WriteCancel([]byte, <-chan struct{}) (int, error) { return 0, syscall.EINVAL }

// Poll: readable once it has expired.
func (t *timerfd) Poll() (int16, <-chan struct{}) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.countLocked()
	if t.ticks > 0 {
		return pollIn, t.changed
	}
	return 0, t.changed
}

func (t *timerfd) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.due = 0
	t.armLocked()
	return nil
}

func (t *timerfd) Stat() (fs.FileInfo, error) { return anonInfo("timerfd"), nil }

// itimerspec is {interval, value} as the struct holds them.
func (t *timerfd) spec() []byte {
	b := make([]byte, itimerspecBytes)
	left := time.Duration(0)
	if t.due != 0 {
		left = max(t.due-t.now(), time.Nanosecond)
	}
	for i, d := range []time.Duration{t.interval, left} {
		binary.LittleEndian.PutUint64(b[16*i:], uint64(d/time.Second))
		binary.LittleEndian.PutUint64(b[16*i+8:], uint64(d%time.Second))
	}
	return b
}

// timerfd_create(clockid, flags): TFD_NONBLOCK, TFD_CLOEXEC.
func sysTimerfdCreateFn(p *Process, a [6]uint64) (int64, bool) {
	clock, flags := a[0], int(a[1])
	switch {
	case flags&^(oNonblock|oCloexec) != 0:
		return ok(-int64(syscall.EINVAL))
	case clock == clockRealtimeAlarm || clock == clockBoottimeAlarm:
		if c := p.Cred(); !c.capable(capWakeAlarm) {
			return ok(-int64(syscall.EPERM))
		}
	case clock != clockRealtime && clock != clockMonotonic && clock != clockBoottime:
		return ok(-int64(syscall.EINVAL))
	}
	f := newFile(&timerfd{clock: clock, changed: make(chan struct{})}, nil)
	f.flags = oRDWR | flags&oNonblock
	n, err := p.fds.add(f, 0, flags&oCloexec != 0)
	if err != nil {
		f.unref()
		return ok(errno(err))
	}
	return ok(int64(n))
}

// timerOf is the timerfd fd names (EBADF, or EINVAL for another file).
func (p *Process) timerOf(fd uint64) (*timerfd, int64) {
	f := p.fds.get(fd)
	if f == nil {
		return nil, -int64(syscall.EBADF)
	}
	t, isT := f.f.(*timerfd)
	if !isT {
		return nil, -int64(syscall.EINVAL)
	}
	return t, 0
}

// timerfd_settime(fd, flags, new, old).
func sysTimerfdSettimeFn(p *Process, a [6]uint64) (int64, bool) {
	t, e := p.timerOf(a[0])
	if e < 0 {
		return ok(e)
	}
	if a[1]&^(tfdTimerAbstime|tfdCancelOnSet) != 0 {
		return ok(-int64(syscall.EINVAL))
	}
	interval, e := p.readTimespec(a[2])
	if e < 0 {
		return ok(e)
	}
	value, e := p.readTimespec(a[2] + 16)
	if e < 0 {
		return ok(e)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.countLocked()
	if a[3] != 0 {
		if err := p.mem.CopyOut(a[3], t.spec()); err != nil {
			return ok(errno(err))
		}
	}
	t.interval, t.ticks = interval, 0
	switch {
	case value == 0:
		t.due = 0
	case a[1]&tfdTimerAbstime != 0:
		t.wall = t.clock == clockRealtime || t.clock == clockRealtimeAlarm
		t.due = value
	default:
		t.wall, t.due = false, time.Duration(nanotime())+value
	}
	t.armLocked()
	return ok(0)
}

// timerfd_gettime(fd, curr).
func sysTimerfdGettimeFn(p *Process, a [6]uint64) (int64, bool) {
	t, e := p.timerOf(a[0])
	if e < 0 {
		return ok(e)
	}
	t.mu.Lock()
	t.countLocked()
	b := t.spec()
	t.mu.Unlock()
	return ok(errno(p.mem.CopyOut(a[1], b)))
}

func init() {
	table[283] = sysTimerfdCreateFn
	table[286] = sysTimerfdSettimeFn
	table[287] = sysTimerfdGettimeFn
}
