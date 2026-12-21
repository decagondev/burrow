package proc_test

// waitid_bug0258_test.go - BUG-0258: a child's stop woke its waiting parent
// and sent the SIGCHLD that interrupts it in the same moment, and waitChild's
// select picked either: half the time waitid said EINTR (or restarted, with
// SA_RESTART, and TestStopSigchldAndWaitid read an empty siginfo) while the
// stop it was waiting for was there. Linux looks again before giving up.
// The hook puts both events between the scan and the wait every time.

import (
	"syscall"
	"testing"
	"time"

	"burrow/kernel/proc"
)

func TestBug0258WaitSeesTheEventItsSigchldInterrupts(t *testing.T) {
	r := newRig(t)
	const saNodefer = 0x40000000
	for round := 0; round < 32; round++ { // a fresh parent and child each round: no SIGCHLD left over
		p := r.spawn()
		r.install(p, 17, saNodefer)
		child, _ := r.forkChild(p, p.TID())
		if e := r.call(p, 109, uint64(child), uint64(child)); e != 0 { // a job of its own
			t.Fatalf("setpgid = %d", e)
		}
		stopped := false
		restore := proc.SetAfterWaitScan(func(th *proc.Thread) {
			if stopped {
				return
			}
			stopped = true
			r.sys.Kill(child, sigSTOP)
			for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
				if s, _ := r.sys.Process(int(child)); s.State == 'T' && proc.SignalWoken(th) {
					return
				}
			}
		})
		r.put(p, scratch+400, make([]byte, 128))
		e := r.call(p, 247, 1, uint64(child), scratch+400, wUntraced, 0) // waitid(P_PID, WSTOPPED)
		restore()
		si := read(p, scratch+400, 28)
		if e != 0 || le.Uint32(si[0:]) != 17 || le.Uint32(si[16:]) != uint32(child) {
			t.Fatalf("round %d: waitid = %d (EINTR is %d), siginfo signo %d pid %d; want the stop of %d",
				round, e, -int64(syscall.EINTR), le.Uint32(si[0:]), le.Uint32(si[16:]), child)
		}
		r.sys.Kill(child, sigKILL)
	}
}
