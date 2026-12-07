package proc_test

import "testing"

// W45-S03: prctl's timer slack is kept per thread: 50 µs by default, the
// value set, the default again after 0 (OpenJDK's TestTimerSlack).
func TestTimerSlack(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	if v := r.call(p, 157, 30); v != 50000 { // PR_GET_TIMERSLACK
		t.Errorf("default slack = %d, want 50000", v)
	}
	if e := r.call(p, 157, 29, 1000); e != 0 { // PR_SET_TIMERSLACK
		t.Fatalf("set = %d", e)
	}
	if v := r.call(p, 157, 30); v != 1000 {
		t.Errorf("slack = %d, want 1000", v)
	}
	r.call(p, 157, 29, 0)
	if v := r.call(p, 157, 30); v != 50000 {
		t.Errorf("slack after 0 = %d, want the default", v)
	}
}
