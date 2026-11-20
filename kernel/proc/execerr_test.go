package proc_test

// execerr_test.go - BUG-0042: an execve that runs out of memory says
// ENOMEM, not ENOEXEC, and leaves the caller as it was.

import (
	"syscall"
	"testing"
)

func TestBug0042ExecveOutOfMemoryIsENOMEM(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	oldAS := r.nu.Thread(p.TID()).AS
	name := r.str(p, scratch, "/bin/prog")
	r.nu.LimitFrames(r.nu.FramesInUse())
	if e := r.call(p, 59, name, 0, 0); e != -int64(syscall.ENOMEM) {
		t.Errorf("execve with no frames left = %d, want ENOMEM", e)
	}
	if th := r.nu.Thread(p.TID()); th.AS != oldAS {
		t.Errorf("the failed execve changed the address space")
	}
	r.nu.LimitFrames(0)
	if e := r.call(p, 59, name, 0, 0); e != 0 {
		t.Errorf("execve with memory again = %d", e)
	}
}
