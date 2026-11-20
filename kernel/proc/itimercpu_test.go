package proc_test

// itimercpu_test.go - W29-S03: ITIMER_VIRTUAL counts user time and
// ITIMER_PROF user and system time: getitimer reports the CPU time left,
// and once the process has used it SIGPROF arrives (its default action
// ends the process).

import (
	"testing"
	"time"
)

func TestItimerProfFires(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	val := make([]byte, 32) // it_interval 0, it_value 100 ms
	le.PutUint64(val[24:], 100000)
	r.put(p, scratch, val)
	if e := r.call(p, 38, 1, scratch, 0); e != 0 { // ITIMER_VIRTUAL
		t.Fatalf("setitimer(ITIMER_VIRTUAL) = %d", e)
	}
	r.nu.SetTimes(p.TID(), 40*time.Millisecond, 500*time.Millisecond)
	if e := r.call(p, 36, 1, scratch+64); e != 0 || le.Uint64(read(p, scratch+64+24, 8)) != 60000 {
		t.Errorf("getitimer(ITIMER_VIRTUAL) = %d, %d us left, want 60000 (user time only)", e, le.Uint64(read(p, scratch+64+24, 8)))
	}
	r.call(p, 38, 1, 0, 0)                         // disarm it: a NULL new value is zero
	if e := r.call(p, 38, 2, scratch, 0); e != 0 { // ITIMER_PROF: 100 ms of user and system time
		t.Fatalf("setitimer(ITIMER_PROF) = %d", e)
	}
	r.nu.SetTimes(p.TID(), 400*time.Millisecond, 300*time.Millisecond)
	if st, why := wait(t, p); st != 128+27 {
		t.Errorf("status %d (%s), want 155: killed by SIGPROF", st, why)
	}
}
