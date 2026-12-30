package proc

// sockwait.go - SO_RCVTIMEO and SO_SNDTIMEO on sockets (W48-S05; BUG-0306 Unix:
// .NET's Socket.ReceiveTimeout and SendTimeout are these options, and its
// tests hung in a blocking read that never timed out). Kept as Linux's
// sock_set_timeout keeps them: a struct timeval, 0 waiting for ever, a
// negative one not waiting, tv_usec outside [0, 1e6) EDOM. A blocking
// receive or accept that waits longer than SO_RCVTIMEO fails with EAGAIN,
// a send with what it wrote or EAGAIN, a connect with EINPROGRESS (the
// connection carries on), as Linux. Never touches a non-blocking call.
// Docs: POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"sync/atomic"
	"syscall"
	"time"
)

const timevalBytes = 16

// sockTimeouts is a socket's two timeouts, 0 for none.
type sockTimeouts struct {
	rcv, snd time.Duration
}

// timeoutSock is a socket that keeps SO_RCVTIMEO and SO_SNDTIMEO.
type timeoutSock interface {
	timeouts() *sockTimeouts
	lock() func()
}

// parseTimeval is Linux's sock_set_timeout over a struct timeval.
func parseTimeval(b []byte) (time.Duration, int64) {
	if len(b) < timevalBytes {
		return 0, -int64(syscall.EINVAL)
	}
	sec := int64(binary.LittleEndian.Uint64(b[0:]))
	usec := int64(binary.LittleEndian.Uint64(b[8:]))
	switch {
	case usec < 0 || usec >= 1000000:
		return 0, -int64(syscall.EDOM)
	case sec < 0:
		return time.Nanosecond, 0 // do not wait (Linux's timeout of 0 jiffies)
	case sec >= int64(time.Duration(1<<62)/time.Second): // MAX_SCHEDULE_TIMEOUT
		return 0, 0
	}
	return time.Duration(sec)*time.Second + time.Duration(usec)*time.Microsecond, 0
}

// timevalBytesOf is d as getsockopt returns it.
func timevalBytesOf(d time.Duration) []byte {
	b := make([]byte, timevalBytes)
	binary.LittleEndian.PutUint64(b[0:], uint64(d/time.Second))
	binary.LittleEndian.PutUint64(b[8:], uint64(d%time.Second/time.Microsecond))
	return b
}

func isTimeoutOption(level, name uint64) bool {
	return level == solSocket && (name == soRcvtimeo || name == soSndtimeo)
}

// setTimeout is setsockopt(SO_RCVTIMEO or SO_SNDTIMEO) with b the value;
// a netlink socket keeps no timeouts: it takes it and forgets it.
func setTimeout(s sockOptioner, name uint64, b []byte) int64 {
	d, e := parseTimeval(b)
	if e < 0 {
		return e
	}
	ts, keeps := s.(timeoutSock)
	if !keeps {
		return 0
	}
	defer ts.lock()()
	if name == soRcvtimeo {
		ts.timeouts().rcv = d
	} else {
		ts.timeouts().snd = d
	}
	return 0
}

// timeoutOption is getsockopt(SO_RCVTIMEO or SO_SNDTIMEO).
func timeoutOption(ts timeoutSock, name uint64) []byte {
	defer ts.lock()()
	if name == soRcvtimeo {
		return timevalBytesOf(ts.timeouts().rcv)
	}
	return timevalBytesOf(ts.timeouts().snd)
}

// callDeadline is one call's timeout, its timer started at the first wait.
type callDeadline struct {
	d time.Duration
	t *time.Timer
}

func (c *callDeadline) ch() <-chan time.Time {
	if c == nil || c.d <= 0 {
		return nil
	}
	if c.t == nil {
		c.t = time.NewTimer(c.d)
	}
	return c.t.C
}

func (c *callDeadline) stop() {
	if c != nil && c.t != nil {
		c.t.Stop()
	}
}

// waitTimed is waitFor with a deadline: EAGAIN once it passes.
func waitTimed(ch <-chan struct{}, block bool, cancel <-chan struct{}, dl *callDeadline) error {
	if !block {
		return syscall.EAGAIN
	}
	select {
	case <-ch:
		return nil
	case <-cancel:
		return syscall.EINTR
	case <-dl.ch():
		return syscall.EAGAIN
	}
}

func (s *inetSock) timeouts() *sockTimeouts { return &s.tmo }

func (s *inetSock) lock() func() {
	s.mu.Lock()
	return s.mu.Unlock
}

// rcvDeadline and sndDeadline are a new call's deadlines.
func (s *inetSock) rcvDeadline() *callDeadline {
	defer s.lock()()
	return &callDeadline{d: s.tmo.rcv}
}

func (s *inetSock) sndDeadline() *callDeadline {
	defer s.lock()()
	return &callDeadline{d: s.tmo.snd}
}

func (e *sockEnd) timeouts() *sockTimeouts { return &e.tmo }

func (e *sockEnd) lock() func() {
	e.mu.Lock()
	return e.mu.Unlock
}

// rcvTimeout and sndTimeout are a Unix socket's timeouts for a new call.
func (e *sockEnd) rcvTimeout() time.Duration { defer e.lock()(); return e.tmo.rcv }
func (e *sockEnd) sndTimeout() time.Duration { defer e.lock()(); return e.tmo.snd }

// timed runs op, which waits until cancel closes and then fails with EINTR,
// for at most d (0: for ever); EAGAIN once d has passed (BUG-0306).
func timed(d time.Duration, cancel <-chan struct{}, op func(cancel <-chan struct{}) error) error {
	if d <= 0 {
		return op(cancel)
	}
	var late atomic.Bool
	stop, done := make(chan struct{}), make(chan struct{})
	defer close(done)
	go func() {
		tm := time.NewTimer(d)
		defer tm.Stop()
		select {
		case <-tm.C:
			late.Store(true)
			close(stop)
		case <-cancel:
			close(stop)
		case <-done:
		}
	}()
	err := op(stop)
	if err == syscall.EINTR && late.Load() {
		return syscall.EAGAIN
	}
	return err
}
