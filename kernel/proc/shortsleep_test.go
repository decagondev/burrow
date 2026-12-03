package proc_test

// shortsleep_test.go - W41-S10, BUG-0143: nanosleep of a few microseconds
// never returns before its time and does not wait for a timer's tick;
// a longer one still sleeps its whole time.

import (
	"encoding/binary"
	"testing"
	"time"
)

func TestBug0143ShortSleepIsShort(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	const nrNanosleep = 35
	sleep := func(d time.Duration) time.Duration {
		var ts [16]byte
		binary.LittleEndian.PutUint64(ts[8:], uint64(d))
		r.put(p, scratch, ts[:])
		start := time.Now()
		if e := r.call(p, nrNanosleep, scratch, 0); e != 0 {
			t.Fatalf("nanosleep(%v) = %d", d, e)
		}
		return time.Since(start)
	}
	for _, d := range []time.Duration{3 * time.Microsecond, 20 * time.Microsecond, 100 * time.Microsecond} {
		best := time.Hour
		for i := 0; i < 20; i++ {
			got := sleep(d)
			if got < d {
				t.Fatalf("nanosleep(%v) returned after %v", d, got)
			}
			best = min(best, got)
		}
		if best > d+time.Millisecond {
			t.Errorf("nanosleep(%v) took at least %v", d, best)
		}
	}
	if got := sleep(5 * time.Millisecond); got < 5*time.Millisecond {
		t.Errorf("nanosleep(5ms) returned after %v", got)
	}
}
