package proc

// timerslack.go - prctl's PR_SET_TIMERSLACK and PR_GET_TIMERSLACK (W45-S03):
// a thread's timer slack in nanoseconds, kept and reported as Linux does
// (0 restores the default of 50 µs; a new thread starts with its
// creator's), though Burrow's timers fire without one. HotSpot's
// -XX:TimerSlack sets it on every thread and logs what PR_GET_TIMERSLACK
// says (OpenJDK's TestTimerSlack). Never changes how a timer fires.
// Docs: POSIX_COVERAGE.md; docs/04-plan/waves/WAVE-45-java.md (S03).

const (
	prSetTimerslack     = 29
	prGetTimerslack     = 30
	defaultTimerSlackNs = 50000
)

// slackPrctl answers the two options; handled is false for any other.
func (t *Thread) slackPrctl(a [6]uint64) (res int64, handled bool) {
	switch a[0] {
	case prSetTimerslack:
		t.slackNs.Store(int64(a[1])) // 0: the default again
		return 0, true
	case prGetTimerslack:
		if v := t.slackNs.Load(); v != 0 {
			return v, true
		}
		return defaultTimerSlackNs, true
	}
	return 0, false
}
