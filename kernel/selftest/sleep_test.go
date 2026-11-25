package selftest

// sleep_test.go - BUG-0099: an overshooting sleep round is slept again once;
// a second overshoot and any early wake-up still fail.

import (
	"strings"
	"testing"
	"time"
)

// withSleeps makes sleptFor return each of got in turn.
func withSleeps(t *testing.T, got ...time.Duration) {
	t.Helper()
	old := sleptFor
	t.Cleanup(func() { sleptFor = old })
	sleptFor = func(time.Duration) time.Duration {
		if len(got) == 0 {
			return 100 * time.Millisecond
		}
		d := got[0]
		got = got[1:]
		return d
	}
}

func TestSleepOvershootOnceIsSleptAgainBug0099(t *testing.T) {
	cfg := Config{SleepRounds: 3, Sleep: 100 * time.Millisecond, SleepSlack: 0.10}
	ms := time.Millisecond
	withSleeps(t, 101*ms, 115*ms, 102*ms, 100*ms) // round 1 overshoots, then passes
	detail, err := checkSleep(cfg)
	if err != nil || !strings.Contains(detail, "1 slept again") {
		t.Fatalf("one overshoot: %q, %v", detail, err)
	}
	withSleeps(t, 115*ms, 116*ms) // twice over: a timer that fires late
	if _, err := checkSleep(cfg); err == nil || !strings.Contains(err.Error(), "twice over") {
		t.Fatalf("two overshoots: %v, want a failure", err)
	}
	withSleeps(t, 100*ms, 99*ms) // early: never forgiven
	if _, err := checkSleep(cfg); err == nil {
		t.Fatal("an early wake-up passed")
	}
	withSleeps(t, 115*ms, 99*ms) // an overshoot then an early second try
	if _, err := checkSleep(cfg); err == nil {
		t.Fatal("an early second try passed")
	}
}
