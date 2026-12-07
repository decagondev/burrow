package procfs

// stat_test.go - /proc/stat's btime (BUG-0164): now less the uptime,
// whenever /proc was mounted, so a process's start (btime plus its
// starttime) is when it started. OpenJDK's ProcessHandle/InfoTest found a
// child that seemed to start two seconds after its spawn returned.

import (
	"strings"
	"testing"
	"time"
)

// setNow makes the wall clock read at until the test ends.
func setNow(t *testing.T, at time.Time) {
	old := now
	now = func() time.Time { return at }
	t.Cleanup(func() { now = old })
}

func TestBUG0164BtimeIsNowLessUptime(t *testing.T) {
	f := testFS() // Boot says 2030-01-02 03:04:05, the uptime 125.34 s
	setNow(t, time.Date(2030, 1, 2, 3, 6, 20, 0, time.UTC))
	if got := strings.Fields(strings.SplitAfter(read(t, f, "stat"), "btime ")[1])[0]; got != "1893553454" {
		t.Errorf("btime %s, want 1893553454 (03:06:20 less 125.34 s)", got)
	}
}
