package proc_test

import (
	"syscall"
	"testing"

	"burrow/kernel/proc"
)

const (
	pAll, pPID                   = 0, 1
	wNoHang, wExited, wNoWait    = 1, 4, 0x01000000
	siSigno, siCode, siPid, siSt = 0, 8, 16, 24
)

// waitid as QProcess uses it: an exited child's siginfo, WNOHANG while it
// runs, WNOWAIT leaving it for a later wait.
func TestWaitid(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	if e := r.call(p, 247, pAll, 0, scratch, wExited); e != -int64(syscall.ECHILD) {
		t.Errorf("waitid with no children = %d", e)
	}
	child := r.call(p, 57)
	kid := r.newestThread(p.TID())
	r.put(p, scratch, make([]byte, 128))
	if e := r.call(p, 247, pPID, uint64(child), scratch, wExited|wNoHang); e != 0 || le.Uint32(read(p, scratch+siPid, 4)) != 0 {
		t.Errorf("WNOHANG while the child runs = %d, si_pid %d", e, le.Uint32(read(p, scratch+siPid, 4)))
	}
	r.nu.Inject(proc.Request{TID: kid, Nr: 231, Args: [6]uint64{3}}) // exit_group(3)
	if e := r.call(p, 247, pPID, uint64(child), scratch, wExited|wNoWait); e != 0 {
		t.Fatalf("waitid WNOWAIT = %d", e)
	}
	info := read(p, scratch, 28)
	if le.Uint32(info[siSigno:]) != 17 || le.Uint32(info[siCode:]) != 1 || le.Uint32(info[siPid:]) != uint32(child) || le.Uint32(info[siSt:]) != 3 {
		t.Errorf("siginfo signo %d code %d pid %d status %d", le.Uint32(info[siSigno:]), le.Uint32(info[siCode:]),
			le.Uint32(info[siPid:]), le.Uint32(info[siSt:]))
	}
	if got := r.call(p, 61, uint64(child), scratch+200, 0); got != child { // WNOWAIT left it to be reaped
		t.Errorf("wait4 after WNOWAIT = %d", got)
	}
	if e := r.call(p, 247, 3, 5, scratch, wExited); e != -int64(syscall.EBADF) { // P_PIDFD of no descriptor
		t.Errorf("P_PIDFD of a closed descriptor = %d", e)
	}
}

// BUG-0116: waitid(P_PIDFD) as GLib 2.90's child watch uses it: WNOHANG
// while the child runs, then its exit status; another child is not its.
func TestWaitidPidfd(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	r.call(p, 57) // another child, which the pidfd does not name
	first := r.newestThread(p.TID())
	child := r.call(p, 57)
	kid := r.newestThread(first)
	pfd := r.call(p, 434, uint64(child), 0) // pidfd_open
	if pfd < 0 {
		t.Fatalf("pidfd_open = %d", pfd)
	}
	r.put(p, scratch, make([]byte, 128))
	if e := r.call(p, 247, 3, uint64(pfd), scratch, wExited|wNoHang); e != 0 || le.Uint32(read(p, scratch+siPid, 4)) != 0 {
		t.Errorf("WNOHANG while the child runs = %d, si_pid %d", e, le.Uint32(read(p, scratch+siPid, 4)))
	}
	r.nu.Inject(proc.Request{TID: kid, Nr: 231, Args: [6]uint64{0}}) // exit_group(0)
	if e := r.call(p, 247, 3, uint64(pfd), scratch, wExited); e != 0 {
		t.Fatalf("waitid(P_PIDFD) = %d", e)
	}
	info := read(p, scratch, 28)
	if le.Uint32(info[siCode:]) != 1 || le.Uint32(info[siPid:]) != uint32(child) || le.Uint32(info[siSt:]) != 0 {
		t.Errorf("siginfo code %d pid %d status %d", le.Uint32(info[siCode:]), le.Uint32(info[siPid:]), le.Uint32(info[siSt:]))
	}
	if e := r.call(p, 247, 3, uint64(pfd), scratch, wExited|wNoHang); e != -int64(syscall.ECHILD) {
		t.Errorf("waitid(P_PIDFD) of a reaped child = %d", e)
	}
	if e := r.call(p, 247, 3, 0, scratch, wExited); e != -int64(syscall.EBADF) { // the terminal, not a pidfd
		t.Errorf("P_PIDFD of a terminal = %d", e)
	}
}

// BUG-0116: clone(CLONE_PIDFD) as Qt's forkfd uses it once waitid takes
// P_PIDFD: the parent gets a pidfd for the child at parent_tid, the child
// does not, and waitid(P_PIDFD) on it reaps the child.
func TestClonePidfd(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	r.put(p, scratch, make([]byte, 128))
	child := r.call(p, 56, 0x1000|17, 0, scratch+200, 0, 0) // CLONE_PIDFD|SIGCHLD
	if child <= 0 {
		t.Fatalf("clone(CLONE_PIDFD) = %d", child)
	}
	kid := r.newestThread(p.TID())
	pfd := le.Uint32(read(p, scratch+200, 4))
	parent, _ := r.sys.Process(p.PID)
	c, _ := r.sys.Process(int(child))
	parent.Full()
	c.Full()
	if len(parent.Files) != 4 || len(c.Files) != 3 || pfd != 3 {
		t.Errorf("pidfd %d; parent's descriptors %+v, child's %+v", pfd, parent.Files, c.Files)
	}
	r.nu.Inject(proc.Request{TID: kid, Nr: 231, Args: [6]uint64{7}}) // exit_group(7)
	if e := r.call(p, 247, 3, uint64(pfd), scratch, wExited); e != 0 || le.Uint32(read(p, scratch+siSt, 4)) != 7 {
		t.Errorf("waitid(P_PIDFD) = %d, status %d", e, le.Uint32(read(p, scratch+siSt, 4)))
	}
	if e := r.call(p, 56, 0x1000|0x100000|17, 0, scratch+200, 0, 0); e != -int64(syscall.EINVAL) {
		t.Errorf("CLONE_PIDFD with CLONE_PARENT_SETTID = %d", e) // both write parent_tid
	}
}
