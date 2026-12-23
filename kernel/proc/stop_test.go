package proc_test

// stop_test.go - W35-S01: stopped processes. SIGSTOP stops a child computing
// in ring 3 and a child blocked in a call; the parent's wait4 with WUNTRACED
// sees the stop once, /proc says T, SIGCONT continues it (WCONTINUED) and
// the interrupted call runs again; SIGCHLD tells the parent with
// CLD_STOPPED; SIGKILL ends a stopped process; a stopped process's other
// threads stop too; waitid with WSTOPPED fills the siginfo.

import (
	"testing"
	"time"

	"burrow/kernel/proc"
	"burrow/kernel/tty"
)

const (
	sigSTOP, sigCONT, sigTSTP, sigKILL = 19, 18, 20, 9
	wUntraced, wContinued, wNoHangF    = 2, 8, 1
)

// forkChild forks p and returns the child's pid and thread.
func (r *rig) forkChild(p *proc.Process, after uint64) (int64, uint64) {
	child := r.call(p, 57)
	return child, r.newestThread(after)
}

// waitStatus is wait4(pid, &st, options) and the status it wrote.
func (r *rig) waitStatus(p *proc.Process, pid int64, options uint64) (int64, uint32) {
	r.put(p, scratch+300, make([]byte, 4))
	got := r.call(p, 61, uint64(pid), scratch+300, options, 0)
	return got, le.Uint32(read(p, scratch+300, 4))
}

func TestStopAndContinueComputingChild(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	child, _ := r.forkChild(p, p.TID())
	r.sys.Kill(child, sigSTOP)
	if got, st := r.waitStatus(p, child, wUntraced); got != child || st != sigSTOP<<8|0x7F {
		t.Fatalf("wait4(WUNTRACED) = %d, status %#x, want %d stopped by SIGSTOP", got, st, child)
	}
	if s, _ := r.sys.Process(int(child)); s.State != 'T' {
		t.Errorf("/proc state of a stopped process = %c, want T", s.State)
	}
	if got, _ := r.waitStatus(p, child, wUntraced|wNoHangF); got != 0 {
		t.Errorf("a stop is reported once: a second wait4 = %d", got)
	}
	r.sys.Kill(child, sigCONT)
	if got, st := r.waitStatus(p, child, wContinued); got != child || st != 0xFFFF {
		t.Fatalf("wait4(WCONTINUED) = %d, status %#x, want %d continued", got, st, child)
	}
	if s, _ := r.sys.Process(int(child)); s.State == 'T' {
		t.Error("still T after SIGCONT")
	}
	r.sys.Kill(child, sigKILL)
	if got, st := r.waitStatus(p, child, 0); got != child || st != sigKILL {
		t.Errorf("wait4 after SIGKILL = %d, status %#x", got, st)
	}
}

// A child blocked in read stops; SIGCONT runs the read again (RIP back on
// the SYSCALL, RAX its number), as Linux restarts a call no handler saw.
func TestStoppedCallRestarts(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	r.call(p, 22, scratch) // pipe: 3 and 4, inherited
	child, kid := r.forkChild(p, p.TID())
	regs := proc.FreshRegs(0x400262, proc.StackTop-0x1000) // just after its SYSCALL
	r.nu.SetRegs(kid, regs)
	r.nu.Inject(proc.Request{TID: kid, Nr: 0, Args: [6]uint64{3, scratch + 64, 10}})
	time.Sleep(10 * time.Millisecond) // blocked in read
	r.sys.Kill(child, sigSTOP)
	if got, st := r.waitStatus(p, child, wUntraced); got != child || st != sigSTOP<<8|0x7F {
		t.Fatalf("wait4(WUNTRACED) = %d, status %#x", got, st)
	}
	select {
	case v := <-r.nu.Thread(kid).Replies:
		t.Fatalf("a stopped thread was answered (%d)", v)
	case <-time.After(50 * time.Millisecond):
	}
	r.sys.Kill(child, sigCONT)
	if v := r.await(kid); v != 0 {
		t.Errorf("the answer after SIGCONT = %d, want 0 (read's number, to run again)", v)
	}
	if h := r.nu.Snapshot(kid).Regs; h.RIP != 0x400260 {
		t.Errorf("rip after SIGCONT %#x, want 0x400260 (the SYSCALL again)", h.RIP)
	}
	r.sys.Kill(child, sigKILL)
}

// SIGCHLD with CLD_STOPPED reaches a parent with a handler; SA_NOCLDSTOP
// keeps it quiet, and a stop in a second thread's process holds every
// thread; waitid(WSTOPPED) fills the siginfo; SIGTSTP stops too.
func TestStopSigchldAndWaitid(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	r.install(p, 17, saRestart) // SIGCHLD
	child, kid := r.forkChild(p, p.TID())
	stack := uint64(proc.StackTop - 0x8000)
	tid := r.callAs(kid, 56, 0x100|0x200|0x400|0x800|0x10000|0x40000, stack, 0, 0, 0) // a second thread
	if tid <= 0 {
		t.Fatalf("clone = %d", tid)
	}
	if e := r.call(p, 109, uint64(child), uint64(child)); e != 0 { // a job of its own: not orphaned, so SIGTSTP stops
		t.Fatalf("setpgid = %d", e)
	}
	r.sys.Kill(child, sigTSTP)
	r.put(p, scratch+400, make([]byte, 128))
	var si []byte
	for i := 0; i < 2; i++ { // twice if SIGCHLD came while it waited: SA_RESTART has the program ask again
		if e := r.call(p, 247, 1, uint64(child), scratch+400, wUntraced, 0); e != 0 { // waitid(P_PID, WSTOPPED)
			t.Fatalf("waitid(WSTOPPED) = %d", e)
		}
		if si = read(p, scratch+400, 28); le.Uint32(si[0:]) != 0 {
			break
		}
	}
	if le.Uint32(si[0:]) != 17 || le.Uint32(si[8:]) != 5 || le.Uint32(si[16:]) != uint32(child) || le.Uint32(si[24:]) != sigTSTP {
		t.Errorf("waitid siginfo: signo %d code %d pid %d status %d, want SIGCHLD CLD_STOPPED %d SIGTSTP",
			le.Uint32(si[0:]), le.Uint32(si[8:]), le.Uint32(si[16:]), le.Uint32(si[24:]), child)
	}
	if s, _ := r.sys.Process(int(child)); s.State != 'T' || len(s.Tasks) != 2 || s.Tasks[1].State != 'T' {
		t.Errorf("/proc of a stopped two-thread process: %c %+v", s.State, s.Tasks)
	}
	r.waitFor(func() bool { return r.nu.Snapshot(p.TID()).RIP == handlerVA }) // SIGCHLD's handler runs
	r.sys.Kill(child, sigKILL)
	r.waitStatus(p, child, 0)
}

// TOSTOP: a background job's write to its terminal stops it with SIGTTOU;
// without TOSTOP, or ignoring SIGTTOU, it writes.
func TestTostopStopsBackgroundWrite(t *testing.T) {
	r := newRig(t)
	term := tty.New(r.console, 30, 100)
	r.sys.SetTerminal(term)
	p := r.spawn()
	term.SetForeground(p.PGID)
	child, kid := r.forkChild(p, p.TID())
	if e := r.call(p, 109, uint64(child), uint64(child)); e != 0 { // a background job
		t.Fatalf("setpgid = %d", e)
	}
	r.put(p, scratch+64, []byte("hi"))
	r.nu.Inject(proc.Request{TID: kid, Nr: 1, Args: [6]uint64{1, scratch + 64, 2}})
	if n := r.await(kid); n != 2 {
		t.Errorf("a background write without TOSTOP = %d, want 2", n)
	}
	tm := term.Termios()
	tm.Lflag |= tty.TOSTOP
	term.SetTermios(tm, false)
	r.nu.Inject(proc.Request{TID: kid, Nr: 1, Args: [6]uint64{1, scratch + 64, 2}})
	if got, st := r.waitStatus(p, child, wUntraced); got != child || st != 22<<8|0x7F {
		t.Errorf("a background write with TOSTOP: wait4 = %d, status %#x, want stopped by SIGTTOU", got, st)
	}
	r.sys.Kill(child, sigKILL)
	r.waitStatus(p, child, 0)
}

// BUG-0122: SIGCHLD's siginfo names the child's real uid (strace -f showed
// si_uid=0 for a uid-1000 child), for a stop and for an exit, as waitid's
// always did.
func TestSigchldCarriesUIDBug0122(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	r.install(p, 17, saRestart)
	r.blockSignals(p, 1<<(17-1))
	if e := r.call(p, 117, 1000, 1000, 1000); e != 0 { // setresuid
		t.Fatalf("setresuid = %d", e)
	}
	child, kid := r.forkChild(p, p.TID())
	take := func(what string) {
		t.Helper()
		if sig := r.call(p, 128, scratch+512, scratch+1024, 0, 8); sig != 17 {
			t.Fatalf("%s: rt_sigtimedwait = %d, want SIGCHLD", what, sig)
		}
		si := read(p, scratch+1024, 24)
		if le.Uint32(si[16:]) != uint32(child) || le.Uint32(si[20:]) != 1000 {
			t.Errorf("%s: SIGCHLD si_pid %d si_uid %d, want %d and 1000", what, le.Uint32(si[16:]), le.Uint32(si[20:]), child)
		}
	}
	// Each SIGCHLD is pending before it is taken (a wait first): a signal
	// that comes to a waiting rt_sigtimedwait also interrupts the fake
	// nucleus's thread, whose answer the next call would read.
	r.sys.Kill(child, sigSTOP)
	r.waitStatus(p, child, wUntraced)
	take("stop")
	r.sys.Kill(child, sigCONT)
	r.waitStatus(p, child, wContinued)
	take("continue")
	r.nu.Inject(proc.Request{TID: kid, Nr: 231, Args: [6]uint64{3}})
	r.waitFor(func() bool { // rt_sigpending: the exit's SIGCHLD comes just after its zombie
		return r.call(p, 127, scratch+600, 8) == 0 && le.Uint64(read(p, scratch+600, 8))&(1<<(17-1)) != 0
	})
	take("exit")
	r.waitStatus(p, child, 0)
}
