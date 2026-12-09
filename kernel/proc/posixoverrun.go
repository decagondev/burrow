package proc

// posixoverrun.go - which overrun count a POSIX timer reports (BUG-0193).
// Linux's timer_getoverrun gives the overruns of the timer's last
// delivered signal (it_overrun_last, set when the signal is taken), not of
// one still pending: a periodic timer read through signalfd and asked
// straight after must not report the next expiry's fresh zero. A timer
// keeps the count of the signal it queued last (queued) and the one taken
// before it (overrun); once that signal is no longer pending it has been
// taken, and its count becomes the one reported. Never sends a signal.
// Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0193), posixtimer.go.

// timerTarget is the thread pt signals (nil: the process) and, while pt's
// signal is still pending there, its siginfo. p.mu is held.
func (p *Process) timerTarget(pt *ptimer) (*Thread, *sigInfo) {
	target := p.threads[pt.tid]
	pending, info := p.pending, p.info[:]
	if pt.notify&sigevThreadID != 0 && target != nil && !target.exited {
		pending, info = target.pending, target.info[:]
	} else {
		target = nil
	}
	if pending&bit(pt.signo) != 0 && info[pt.signo].code == siTimer && info[pt.signo].timerID == pt.id {
		return target, &info[pt.signo]
	}
	return target, nil
}

// lastOverrun is timer_getoverrun's answer for pt. p.mu is held.
func (p *Process) lastOverrun(pt *ptimer) int32 {
	if pt.notify == sigevNone {
		return pt.overrun
	}
	if _, si := p.timerTarget(pt); si == nil { // taken since it was queued
		pt.overrun = pt.queued
	}
	return pt.overrun
}
