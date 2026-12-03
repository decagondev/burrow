package proc

// shortsleep.go - W41-S10, BUG-0143: a sleep of at most shortSleep is
// served by waiting for its deadline with the goroutine yielding, not by a
// timer. The nucleus ticks at 1 kHz, so a timer for 3 or 20 us woke a
// millisecond or more later; Go's runtime sleeps that briefly in its
// scheduler and locks (usleep), tens of thousands of times in a podman
// pull. Linux returns such a sleep within its 50 us timer slack. Never
// returns before the deadline, and a signal still interrupts it (EINTR, as
// the timer's select does).
// Docs: docs/02-architecture/POSIX_COVERAGE.md (nanosleep).

import (
	"runtime"
	"syscall"
	"time"
)

const shortSleep = 100 * time.Microsecond

// shortSleepFor waits d (0 < d <= shortSleep) on the clock nanotime reads.
func (t *Thread) shortSleepFor(d time.Duration) int64 {
	deadline := nanotime() + int64(d)
	cancel := t.cancel()
	for nanotime() < deadline {
		select {
		case <-cancel:
			return -int64(syscall.EINTR)
		default:
		}
		runtime.Gosched()
	}
	return 0
}
