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
// signal is still pending there, its siginfo; gone is true when that thread
// has ended (its signals are dropped, as on Linux: BUG-0319). p.mu is held.
func (p *Process) timerTarget(pt *ptimer) (target *Thread, si *sigInfo, gone bool) {
	pending, info := p.pending, p.info[:]
	if pt.notify == sigevThreadID {
		target = p.threads[pt.tid]
		if target == nil || target.exited {
			return nil, nil, true
		}
		pending, info = target.pending, target.info[:]
	}
	if pending&bit(pt.signo) != 0 && info[pt.signo].code == siTimer && info[pt.signo].timerID == pt.id {
		return target, &info[pt.signo], false
	}
	return target, nil, false
}

// lastOverrun is timer_getoverrun's answer for pt. p.mu is held.
func (p *Process) lastOverrun(pt *ptimer) int32 {
	if pt.notify == sigevNone {
		return pt.overrun
	}
	if _, si, _ := p.timerTarget(pt); si == nil { // taken since it was queued
		pt.overrun = pt.queued
	}
	return pt.overrun
}
