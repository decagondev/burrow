package proc

// restart.go - restart_syscall(2) (W34-S01: git's census showed it). Linux
// asks a program to call it when a call interrupted by a signal that ran no
// handler is to resume (ERESTART_RESTARTBLOCK: poll, nanosleep). Burrow
// resumes or fails such a call in kernel/proc itself (signal.go's
// neverRestarted) and never asks for this, so the restart block is always
// empty, and Linux's answer for an empty one is EINTR. It must never
// re-run a call. A call that runs again after a stop goes on with the time
// it had left (timeLeft). Since W35-S02 it also holds the restart rules a call that
// a signal interrupted follows (interrupted, restartFor), traced or not.
// Docs: docs/02-architecture/POSIX_COVERAGE.md.

import (
	"syscall"
	"time"
)

const sysRestartSyscall = 219

// timedCall is a call that waits for a time counted from its start, and
// when that is over (nanotime; 0: no such call).
type timedCall struct {
	nr    uint64
	args  [6]uint64
	until int64
}

// timeLeft is how long call nr with arguments a, which waits for d from
// its start (negative: for ever), still has to wait: d, or what is left of
// it when a stop interrupted the call and it runs again. Until BUG-0319 it
// waited all of d anew.
func (t *Thread) timeLeft(nr uint64, a [6]uint64, d time.Duration) time.Duration {
	again := t.again
	t.again = timedCall{}
	if d < 0 {
		return d
	}
	now := nanotime()
	t.timed = timedCall{nr, a, now + int64(min(d, forever))}
	if again.until != 0 && again.nr == nr && again.args == a {
		t.timed.until = again.until
		return max(time.Duration(again.until-now), 0)
	}
	return d
}

// forever caps a time a program asks to wait: 146 years, so that adding it
// to a clock's reading stays inside a time.Duration (BUG-0319: a time near
// LONG_MAX seconds came out negative, and the wait was over at once).
const forever = time.Duration(1 << 62)

// span is sec seconds and part units as a time.Duration, at most forever.
func span(sec, part int64, unit time.Duration) time.Duration {
	if sec >= int64(forever/time.Second) {
		return forever
	}
	return time.Duration(sec)*time.Second + time.Duration(part)*unit
}

// restart_syscall(): no restart is pending.
func sysRestartSyscallFn(*Process, [6]uint64) (int64, bool) { return ok(-int64(syscall.EINTR)) }

func init() { table[sysRestartSyscall] = sysRestartSyscallFn }

// interrupted marks r, the registers after call nr ended with res, as
// Linux shows a call a signal interrupted: RAX -ERESTARTSYS, or
// -ERESTARTNOHAND for the calls never restarted after a handler.
func (t *Thread) interrupted(r *Regs, res int64, nr uint64) {
	switch {
	case res != -int64(syscall.EINTR) || nr == sysRtSigreturn:
	case neverRestarted[nr] || nr == sysFutex && t.timed.until != 0: // a futex wait with a time: Linux's restart block
		r.RAX = negErrno(errRestartNoHand)
	default:
		r.RAX = negErrno(errRestartSys)
	}
}

// restartFor applies Linux's restart rules to r, the registers of call nr
// (-1: none) that interrupted marked, now that sig (0: none) is delivered
// with act: the call runs again (RIP back on the SYSCALL, RAX its number)
// unless a handler runs that does not restart it, which sees -EINTR.
func (t *Thread) restartFor(r *Regs, nr int64, sig int, act sigaction) {
	if nr < 0 {
		return
	}
	handler := sig != 0 && act.handler != sigDFL && act.handler != sigIGN
	again := false
	switch int64(r.RAX) {
	case -errRestartSys:
		again = !handler || act.flags&saRestart != 0
	case -errRestartNoHand:
		again = !handler
	default:
		return
	}
	if again {
		if !handler {
			t.again = t.timed // it goes on with the time it had left
		}
		r.RIP -= 2
		r.RAX = uint64(nr)
	} else {
		r.RAX = negErrno(int64(syscall.EINTR))
	}
}

// finishUnsignalled ends call nr for finishLeavingReply when no signal is
// left for t: true when res is still to be sent. A call that ended because
// a signal woke t runs again, as Linux restarts it (BUG-0283: another
// thread had taken the signal, and the program saw EINTR); an EINTR of its
// own (a seccomp filter's, restart_syscall's) is the answer. In a stopped
// process the thread waits for SIGCONT first (W35-S01).
func (t *Thread) finishUnsignalled(res int64, nr uint64) bool {
	again := t.woken && res == -int64(syscall.EINTR) && nr != sysRtSigreturn
	if !again && !t.p.isStopped() {
		return true
	}
	var r Regs
	if t.p.sys.nu.Regs(t.nt, &r, false) != nil {
		return true
	}
	r.RAX = uint64(res)
	if again {
		t.interrupted(&r, res, nr)
		t.restartFor(&r, int64(nr), 0, sigaction{})
	}
	if t.holdStopped(r) {
		return false
	}
	if !again {
		return true
	}
	t.resume(&r)
	t.p.sys.nu.Reply(t.nt, int64(r.RAX))
	return false
}

// negErrno is -e as a register holds it.
func negErrno(e int64) uint64 { return uint64(-e) }
