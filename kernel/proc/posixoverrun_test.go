// posixoverrun_test.go - timer_getoverrun reports the last delivered
// signal's overruns, not a pending one's (BUG-0193). Expiries are run by
// hand, so the test never races the clock. Never sleeps on a timer.
package proc_test

import (
	"encoding/binary"
	"testing"
	"time"
)

func TestTimerGetoverrunIsTheLastDeliveredBUG0193(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	fd := timerSignalfd(t, r, p, sigUsr1)
	ev := make([]byte, 64)
	binary.LittleEndian.PutUint32(ev[8:], sigUsr1) // SIGEV_SIGNAL
	r.put(p, scratch+400, ev)
	if e := r.call(p, nrTimerCreate, 1, scratch+400, scratch+100); e != 0 { // CLOCK_MONOTONIC
		t.Fatalf("timer_create = %d", e)
	}
	id := int32(le.Uint32(read(p, scratch+100, 4)))
	if e := r.call(p, nrTimerSettime, uint64(id), 0, itimerspec(r, p, scratch+200, 0, time.Hour), 0); e != 0 {
		t.Fatalf("timer_settime = %d", e)
	}
	for i := 0; i < 3; i++ { // queued, then two overruns
		p.FireTimer(id)
	}
	if over := le.Uint32(readSiginfo(t, r, p, fd)[32:]); over != 2 {
		t.Fatalf("ssi_overrun %d, want 2", over)
	}
	if n := r.call(p, nrTimerGetoverrun, uint64(id)); n != 2 {
		t.Errorf("after the signal was taken: timer_getoverrun = %d, want 2", n)
	}
	p.FireTimer(id) // a new signal pending, no overruns yet
	if n := r.call(p, nrTimerGetoverrun, uint64(id)); n != 2 {
		t.Errorf("with the next signal pending: timer_getoverrun = %d, want the last delivered's 2", n)
	}
	readSiginfo(t, r, p, fd)
	if n := r.call(p, nrTimerGetoverrun, uint64(id)); n != 0 {
		t.Errorf("after the next was taken: timer_getoverrun = %d, want 0", n)
	}
}
