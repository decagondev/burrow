package selftest

// overshoot_test.go - BUG-0106: one overshoot is measured again, two fail,
// an early result fails at once, an error stops it.

import (
	"errors"
	"testing"
	"time"
)

func measures(ds ...time.Duration) func() (time.Duration, error) {
	return func() (time.Duration, error) {
		d := ds[0]
		ds = ds[1:]
		return d, nil
	}
}

func TestWithinMeasuresAnOvershootAgainBug0106(t *testing.T) {
	ms := time.Millisecond
	if took, again, err := Within(measures(100*ms), 90*ms, 130*ms); err != nil || again || took != 100*ms {
		t.Fatalf("in range: %v %v %v", took, again, err)
	}
	if took, again, err := Within(measures(155*ms, 101*ms), 90*ms, 130*ms); err != nil || !again || took != 101*ms {
		t.Fatalf("one overshoot: %v %v %v", took, again, err)
	}
	if _, again, err := Within(measures(155*ms, 136*ms), 90*ms, 130*ms); err == nil || !again {
		t.Fatalf("two overshoots: %v %v, want a failure", again, err)
	}
	if _, _, err := Within(measures(80*ms), 90*ms, 130*ms); err == nil {
		t.Fatal("an early result passed")
	}
	if _, _, err := Within(measures(155*ms, 80*ms), 90*ms, 130*ms); err == nil {
		t.Fatal("an early second result passed")
	}
	bad := errors.New("wait failed")
	if _, _, err := Within(func() (time.Duration, error) { return 0, bad }, 90*ms, 130*ms); !errors.Is(err, bad) {
		t.Fatalf("an error: %v", err)
	}
}
