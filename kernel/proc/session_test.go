package proc_test

// session_test.go - W59-S02, BUG-0328: a session's leader gets its
// terminal by TIOCSCTTY or by opening it, and the end of the leader, of
// its hold on the terminal or of the terminal's other end is SIGHUP for
// those Linux sends it to. user/sessiontest asks the same of Linux.

import (
	"syscall"
	"testing"

	"burrow/kernel/proc"
	"burrow/kernel/tty"
)

const (
	nrSetsid, nrSetpgid = 112, 109
	tiocsctty           = 0x540E
	tiocnotty           = 0x5422
	tiocgsid            = 0x5429
	tiocgpgrp           = 0x540F
	tiocspgrp           = 0x5410
	sigHUP              = 1
	oNOCTTY             = 0x100
)

// newSession makes a child of p that leads a session of its own.
func (r *rig) newSession(p *proc.Process) (sid int64, nt uint64) {
	r.t.Helper()
	child := r.call(p, 57)
	nt = r.lastThread(p.TID())
	if e := r.callAs(nt, nrSetsid); e != child {
		r.t.Fatalf("setsid = %d, want %d", e, child)
	}
	return child, nt
}

// ptyPair opens a pair in p, whose children inherit it.
func (r *rig) ptyPair(p *proc.Process) (master, slave uint64) {
	r.t.Helper()
	m := r.call(p, 2, r.str(p, scratch, "/dev/ptmx"), 2|oNOCTTY)
	s := r.call(p, 2, r.str(p, scratch, "/dev/pts/0"), 2|oNOCTTY)
	if m < 0 || s < 0 {
		r.t.Fatalf("ptmx %d, pts/0 %d", m, s)
	}
	return uint64(m), uint64(s)
}

// job forks a child of the thread nt into a group of its own.
func (r *rig) job(nt uint64) (pid int64, thread uint64) {
	r.t.Helper()
	pid = r.callAs(nt, 57)
	thread = r.lastThread(nt)
	if e := r.callAs(nt, nrSetpgid, uint64(pid), uint64(pid)); e != 0 {
		r.t.Fatalf("setpgid = %d", e)
	}
	return pid, thread
}

func (r *rig) proc(pid int64) *proc.Process { return r.sys.ByPID(int(pid)) }

func (r *rig) alive(pid int64) bool {
	s, ok := r.sys.Process(int(pid))
	return ok && s.State != 'Z'
}

func TestBUG0328OpeningGivesATerminal(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	_, slave := r.ptyPair(p)
	pts, dev := r.str(p, scratch, "/dev/pts/0"), r.str(p, scratch+64, "/dev/tty")
	sid, nt := r.newSession(p)
	none := func(what string) {
		t.Helper()
		if e := r.callAs(nt, 2, dev, 2|oNOCTTY); e != -int64(syscall.ENXIO) {
			t.Errorf("/dev/tty %s = %d, want ENXIO", what, e)
		}
	}
	none("after setsid")
	r.callAs(nt, 2, pts, 2|oNOCTTY)
	none("after an open with O_NOCTTY")
	r.callAs(nt, 2, pts, 1)
	none("after an open for writing only")
	if e := r.callAs(nt, 16, slave, tiocgsid, scratch+512); e != -int64(syscall.ENOTTY) {
		t.Errorf("TIOCGSID without a session = %d, want ENOTTY", e)
	}
	r.callAs(nt, 2, pts, 2)
	if e := r.callAs(nt, 2, dev, 2|oNOCTTY); e < 0 {
		t.Errorf("/dev/tty after opening the slave = %d", e)
	}
	for _, req := range []uint64{tiocgsid, tiocgpgrp} {
		q := r.proc(sid)
		if e := r.callAs(nt, 16, slave, req, scratch+512); e != 0 || int64(le.Uint32(read(q, scratch+512, 4))) != sid {
			t.Errorf("ioctl %#x = %d, %d, want the leader's %d", req, e, le.Uint32(read(q, scratch+512, 4)), sid)
		}
	}
	if e := r.call(p, 16, slave, tiocgpgrp, scratch+512); e != -int64(syscall.ENOTTY) {
		t.Errorf("TIOCGPGRP of another session's terminal = %d, want ENOTTY", e)
	}
}

func TestBUG0328TakingATerminal(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	_, slave := r.ptyPair(p)
	_, a := r.newSession(p)
	_, b := r.newSession(p)
	if e := r.callAs(a, 16, slave, tiocsctty, 0); e != 0 {
		t.Fatalf("TIOCSCTTY = %d", e)
	}
	if e := r.callAs(a, 16, slave, tiocsctty, 0); e != 0 {
		t.Errorf("TIOCSCTTY of its own again = %d", e)
	}
	r.callAs(a, 57)
	kid := r.lastThread(a)
	if e := r.callAs(kid, 16, slave, tiocsctty, 0); e != -int64(syscall.EPERM) {
		t.Errorf("TIOCSCTTY by a member = %d, want EPERM", e)
	}
	if e := r.callAs(b, 16, slave, tiocsctty, 0); e != -int64(syscall.EPERM) {
		t.Errorf("TIOCSCTTY of another session's = %d, want EPERM", e)
	}
	if e := r.callAs(b, 16, slave, tiocsctty, 1); e != 0 {
		t.Errorf("root's TIOCSCTTY with 1 = %d", e)
	}
	if e := r.callAs(a, 16, slave, tiocgsid, scratch+512); e != -int64(syscall.ENOTTY) {
		t.Errorf("the first session after losing it: TIOCGSID = %d, want ENOTTY", e)
	}
}

// session3 is a session on the pair with a job in the foreground, a
// stopped one and one in the background.
func session3(r *rig, p *proc.Process, slave uint64) (sid int64, nt uint64, front, stopped, back int64) {
	r.t.Helper()
	sid, nt = r.newSession(p)
	r.callAs(nt, 16, slave, tiocsctty, 0)
	front, _ = r.job(nt)
	stopped, _ = r.job(nt)
	back, _ = r.job(nt)
	r.put(r.proc(sid), scratch+512, le.AppendUint32(nil, uint32(front)))
	if e := r.callAs(nt, 16, slave, tiocspgrp, scratch+512); e != 0 {
		r.t.Fatalf("TIOCSPGRP = %d", e)
	}
	r.sys.Kill(stopped, sigSTOP)
	r.waitFor(func() bool { s, _ := r.sys.Process(int(stopped)); return s.State == 'T' })
	return
}

func TestBUG0328LeaderEnds(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	_, slave := r.ptyPair(p)
	_, nt, front, stopped, back := session3(r, p, slave)
	r.nu.Inject(proc.Request{TID: nt, Nr: 231})
	r.waitFor(func() bool { return !r.alive(front) && !r.alive(stopped) })
	if !r.alive(back) {
		t.Error("the background job ended too")
	}
	_, other := r.newSession(p)
	if e := r.callAs(other, 16, slave, tiocsctty, 0); e != 0 {
		t.Errorf("the terminal is not free after its session: TIOCSCTTY = %d", e)
	}
}

func TestBUG0328LeaderLetsGo(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	_, slave := r.ptyPair(p)
	_, nt, front, stopped, back := session3(r, p, slave)
	if e := r.callAs(nt, 16, slave, tiocnotty); e != 0 {
		t.Fatalf("TIOCNOTTY = %d", e)
	}
	r.waitFor(func() bool { return !r.alive(front) })
	if !r.alive(stopped) || !r.alive(back) {
		t.Error("TIOCNOTTY ended more than the foreground job")
	}
	if e := r.callAs(nt, 16, slave, tiocnotty); e != -int64(syscall.ENOTTY) {
		t.Errorf("TIOCNOTTY again = %d, want ENOTTY", e)
	}
}

func TestBUG0328MasterCloses(t *testing.T) {
	r := newRig(t)
	emulator, p := r.spawn(), r.spawn()
	master, _ := r.ptyPair(emulator)
	slave := uint64(r.call(p, 2, r.str(p, scratch, "/dev/pts/0"), 2|oNOCTTY))
	sid, _, front, stopped, back := session3(r, p, slave)
	r.call(emulator, 3, master)
	r.waitFor(func() bool { return !r.alive(sid) && !r.alive(front) && !r.alive(stopped) })
	if !r.alive(back) {
		t.Error("the background job ended too")
	}
}

// The console: a program the kernel started leads its session, and what it
// leaves behind does not read the next login's keys.
func TestBUG0328ConsoleSessionEnds(t *testing.T) {
	r := newRig(t)
	term := tty.New(r.console, 30, 100)
	r.sys.SetTerminal(term)
	p := r.spawn()
	p.TakeConsole()
	left, nt := r.job(p.TID())
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: 231})
	r.waitFor(func() bool { return !r.alive(int64(p.PID)) })
	if s := term.Session(); s != 0 || term.Foreground() != 0 {
		t.Errorf("the console still serves session %d, group %d", s, term.Foreground())
	}
	if e := r.callAs(nt, 0, 0, scratch, 1); e != -int64(syscall.EIO) {
		t.Errorf("a read by what was left behind = %d, want EIO", e)
	}
	if !r.alive(left) {
		t.Error("the background job ended")
	}
}
