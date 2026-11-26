package proc_test

// ttyread_test.go - BUG-0041: a process outside the terminal's foreground
// group does not read the foreground's input: with SIGTTIN at its default
// it stops (W35-S01; it got EIO before stopped processes), ignoring SIGTTIN
// it gets EIO, with a handler EINTR as its handler runs; the foreground
// process then reads the line. The background children are forks in groups
// of their own, so their group is not orphaned (the parent is in the
// session's other group).

import (
	"syscall"
	"testing"
	"time"

	"burrow/kernel/proc"
	"burrow/kernel/tty"
	"burrow/kernel/vt"
)

func TestBug0041BackgroundReadOfTheTerminal(t *testing.T) {
	r := newRig(t)
	term := tty.New(r.console, 30, 100)
	r.sys.SetTerminal(term)
	p := r.spawn()
	term.SetForeground(p.PGID)
	background := func(after uint64) uint64 { // a fork in a group of its own
		child := r.call(p, 57)
		kid := r.newestThread(after)
		if e := r.call(p, 109, uint64(child), uint64(child)); e != 0 {
			t.Fatalf("setpgid = %d", e)
		}
		return kid
	}
	kid := background(p.TID())
	r.nu.Inject(proc.Request{TID: kid, Nr: 0, Args: [6]uint64{0, scratch + 64, 100}})
	stoppedPID := r.call(p, 61, ^uint64(0), scratch+300, 2, 0) // wait4(-1, WUNTRACED)
	if st := le.Uint32(read(p, scratch+300, 4)); st != 21<<8|0x7F {
		t.Errorf("a background read with SIGTTIN at its default: wait4 = %d, status %#x, want stopped by SIGTTIN", stoppedPID, st)
	}
	r.call(p, 62, uint64(stoppedPID), 9) // SIGKILL ends it while stopped
	r.call(p, 61, uint64(stoppedPID), 0, 0, 0)
	ignoreTTIN(r, p)
	kid = background(kid)
	r.nu.Inject(proc.Request{TID: kid, Nr: 0, Args: [6]uint64{0, scratch + 64, 100}})
	if e := r.await(kid); e != -int64(syscall.EIO) {
		t.Errorf("a background read ignoring SIGTTIN = %d, want EIO", e)
	}
	act := make([]byte, 32) // struct sigaction: a handler at 0x400200
	le.PutUint64(act, 0x400200)
	r.put(p, scratch+512, act)
	if e := r.call(p, 13, 21, scratch+512, 0, 8); e != 0 { // rt_sigaction(SIGTTIN), inherited by the next fork
		t.Fatalf("rt_sigaction = %d", e)
	}
	kid = background(kid)
	r.nu.Inject(proc.Request{TID: kid, Nr: 0, Args: [6]uint64{0, scratch + 64, 100}})
	r.await(kid)
	if h := r.nu.Snapshot(kid).Regs; h.RIP != 0x400200 { // interrupted: the SIGTTIN handler runs, no input taken
		t.Errorf("a background read with a SIGTTIN handler resumed at %#x, want the handler", h.RIP)
	}
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: 0, Args: [6]uint64{0, scratch + 64, 100}})
	time.Sleep(10 * time.Millisecond)
	for _, c := range []byte("ls\r") {
		term.Input(c)
	}
	if n := r.await(p.TID()); n != 3 {
		t.Errorf("the foreground read = %d, want the line", n)
	}
}

// BUG-0058: a background process that took the console's keyboard (an X
// server started with &) reads the console: on Linux it reads a VT of its
// own. Before it takes the keyboard, the same read is EIO.
func TestBug0058KeyboardOwnerReadsTheConsole(t *testing.T) {
	r := newRig(t)
	term := tty.New(r.console, 30, 100)
	r.sys.SetTerminal(term)
	r.sys.SetVT(vt.New())
	p := r.spawn()
	term.SetForeground(p.PGID)
	ignoreTTIN(r, p) // so the read before KDSKBMODE answers, not stops (W35-S01)
	child := r.call(p, 57)
	kid := r.newestThread(p.TID())
	if e := r.call(p, 109, uint64(child), uint64(child)); e != 0 {
		t.Fatalf("setpgid = %d", e)
	}
	r.nu.Inject(proc.Request{TID: kid, Nr: 0, Args: [6]uint64{0, scratch + 64, 100}})
	if e := r.await(kid); e != -int64(syscall.EIO) {
		t.Fatalf("a background read before KDSKBMODE = %d, want EIO", e)
	}
	r.nu.Inject(proc.Request{TID: kid, Nr: 16, Args: [6]uint64{0, 0x4B45, 2}}) // KDSKBMODE K_MEDIUMRAW
	if e := r.await(kid); e != 0 {
		t.Fatalf("KDSKBMODE = %d", e)
	}
	r.nu.Inject(proc.Request{TID: kid, Nr: 0, Args: [6]uint64{0, scratch + 64, 100}})
	time.Sleep(10 * time.Millisecond)
	for _, c := range []byte("ab\r") {
		term.Input(c)
	}
	if n := r.await(kid); n != 3 {
		t.Errorf("the keyboard owner's read = %d, want the line", n)
	}
}

// BUG-0117: a process that left the session with setsid has no controlling
// terminal, so a terminal it reads (tmux's server, given the client's
// terminal over SCM_RIGHTS) is read freely, as on Linux; before setsid the
// same background read is EIO.
func TestBug0117NewSessionReadsTheTerminal(t *testing.T) {
	r := newRig(t)
	term := tty.New(r.console, 30, 100)
	r.sys.SetTerminal(term)
	p := r.spawn()
	term.SetForeground(p.PGID)
	ignoreTTIN(r, p) // so the read before setsid answers, not stops (W35-S01)
	child := r.call(p, 57)
	kid := r.newestThread(p.TID())
	if e := r.call(p, 109, uint64(child), uint64(child)); e != 0 {
		t.Fatalf("setpgid = %d", e)
	}
	r.nu.Inject(proc.Request{TID: kid, Nr: 0, Args: [6]uint64{0, scratch + 64, 100}})
	if e := r.await(kid); e != -int64(syscall.EIO) {
		t.Fatalf("a background read before setsid = %d, want EIO", e)
	}
	child = r.call(p, 57) // setsid needs a process that leads no group
	kid = r.newestThread(kid)
	r.nu.Inject(proc.Request{TID: kid, Nr: 112}) // setsid
	if e := r.await(kid); e != child {
		t.Fatalf("setsid = %d, want %d", e, child)
	}
	r.nu.Inject(proc.Request{TID: kid, Nr: 0, Args: [6]uint64{0, scratch + 64, 100}})
	time.Sleep(10 * time.Millisecond)
	for _, c := range []byte("ls\r") {
		term.Input(c)
	}
	if n := r.await(kid); n != 3 {
		t.Errorf("a read by a process with no controlling terminal = %d, want the line", n)
	}
}

// ignoreTTIN sets SIGTTIN to SIG_IGN in p (forks inherit it).
func ignoreTTIN(r *rig, p *proc.Process) {
	act := make([]byte, 32)
	le.PutUint64(act, 1) // SIG_IGN
	r.put(p, scratch+512, act)
	if e := r.call(p, 13, 21, scratch+512, 0, 8); e != 0 {
		r.t.Fatalf("rt_sigaction(SIGTTIN, SIG_IGN) = %d", e)
	}
}
