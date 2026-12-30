package proc

// signal.go - delivering signals (W10-S04, threads since W12-S01). A
// process-directed signal (kill) is pending on the process and taken by the
// first thread that does not block it; a thread-directed one (tgkill) is
// pending on that thread. A thread takes a signal when a request of its
// finishes or when an interrupt stop arrives, and runs the handler on its
// own stack or, with SA_ONSTACK, its alternate stack. The system calls are
// in sigcalls.go. Docs: POSIX_COVERAGE.md (Signals).

import (
	"fmt"
	"sort"
	"syscall"
)

// Signals (Linux x86-64 numbers).
const (
	sigHUP   = 1
	sigINT   = 2
	sigQUIT  = 3
	sigTRAP  = 5
	sigABRT  = 6
	sigBUS   = 7
	sigKILL  = 9
	sigPIPE  = 13
	sigTERM  = 15
	sigCONT  = 18
	sigSTOP  = 19
	sigTSTP  = 20
	sigTTIN  = 21
	sigTTOU  = 22
	sigURG   = 23
	sigWINCH = 28
	nSig     = 64

	sigDFL = 0
	sigIGN = 1

	saSiginfo   = 4
	saOnstack   = 0x08000000
	saRestorer  = 0x04000000
	saRestart   = 0x10000000
	saNodefer   = 0x40000000
	saResethand = 0x80000000

	siUser   = 0 // si_code: sent by kill
	siTkill  = -6
	siKernel = 0x80

	unblockable = 1<<(sigKILL-1) | 1<<(sigSTOP-1)
)

// sigaction is struct k_sigaction (32 bytes: handler, flags, restorer, mask).
type sigaction struct{ handler, flags, restorer, mask uint64 }

func bit(sig int) uint64 { return 1 << (sig - 1) }

// ignoredByDefault: SIG_DFL means "ignore" (SIGCONT's continuing happens
// when it is sent, stop.go; since W35-S01 the stop signals stop).
func ignoredByDefault(sig int) bool {
	switch sig {
	case sigCHLD, sigCONT, sigURG, sigWINCH:
		return true
	}
	return false
}

func sigName(sig int) string {
	names := map[int]string{sigHUP: "SIGHUP", sigINT: "SIGINT", sigQUIT: "SIGQUIT", sigILL: "SIGILL",
		sigABRT: "SIGABRT", sigFPE: "SIGFPE", sigKILL: "SIGKILL", sigSEGV: "SIGSEGV", sigPIPE: "SIGPIPE",
		sigTERM: "SIGTERM"}
	if n, ok := names[sig]; ok {
		return n
	}
	return fmt.Sprintf("signal %d", sig)
}

// discarded: sig would be dropped on arrival (p.mu held).
// A traced process keeps them: its tracer sees every signal (W35-S02).
func (p *Process) discarded(sig int) bool {
	act := p.actions[sig]
	return sig != sigKILL && p.traced == 0 && (act.handler == sigIGN || act.handler == sigDFL && ignoredByDefault(sig))
}

// droppedOnArrival is discarded unless a thread blocks sig: a blocked
// signal stays pending whatever its action, since the action may change
// before it is unblocked and signalfd and sigwait take it (Linux's
// sig_ignored; BUG-0137: conmon's SIGCHLD, default-ignored and blocked
// for its signalfd, was dropped). t is the thread it is sent to, or nil
// for the process (p.mu held).
func (p *Process) droppedOnArrival(sig int, t *Thread) bool {
	if !p.discarded(sig) {
		return false
	}
	if t != nil {
		return t.sigMask&bit(sig) == 0
	}
	for _, th := range p.threads {
		if !th.exited && th.sigMask&bit(sig) != 0 {
			return false
		}
	}
	return true
}

// send makes sig pending for p and wakes the first thread (by TID) that
// does not block it: its blocking call returns EINTR, or, computing in
// ring 3, it stops at its next tick (Interrupt).
func (p *Process) send(sig int, info sigInfo) {
	p.mu.Lock()
	if p.cred.User != nil { // W41-S08: si_uid as the receiver names it
		info.uid = p.cred.User.fromKernel(info.uid, false)
	}
	if p.exited || sig < 1 || sig > nSig || len(p.threads) == 0 {
		p.mu.Unlock() // init (no threads) takes no signals
		return
	}
	continued := p.jobControlLocked(sig) // W35-S01: SIGCONT continues even when ignored
	if p.droppedOnArrival(sig, nil) {
		p.mu.Unlock()
		if continued {
			p.notifyParent(cldContinued, sigCONT)
		}
		return
	}
	p.pending |= bit(sig)
	p.info[sig] = info
	p.sigFdNotifyLocked()
	tids := make([]int, 0, len(p.threads))
	for tid := range p.threads {
		tids = append(tids, tid)
	}
	sort.Ints(tids)
	var target *Thread
	for _, tid := range tids {
		if t := p.threads[tid]; !t.exited && (t.sigMask&bit(sig) == 0 || t.waitSet&bit(sig) != 0 || sig == sigKILL) {
			target = t
			break
		}
	}
	if target != nil {
		target.wakeLocked()
	}
	p.mu.Unlock()
	if continued {
		p.notifyParent(cldContinued, sigCONT)
	}
	if target != nil {
		p.sys.nu.Interrupt(target.nt)
	}
}

// send makes sig pending for t alone (tgkill).
func (t *Thread) send(sig int, info sigInfo) {
	p := t.p
	p.mu.Lock()
	if p.cred.User != nil { // W41-S08: si_uid as the receiver names it
		info.uid = p.cred.User.fromKernel(info.uid, false)
	}
	if p.exited || t.exited || sig < 1 || sig > nSig {
		p.mu.Unlock()
		return
	}
	continued := p.jobControlLocked(sig) // a stop or SIGCONT acts on the whole process
	if p.droppedOnArrival(sig, t) {
		p.mu.Unlock()
		if continued {
			p.notifyParent(cldContinued, sigCONT)
		}
		return
	}
	t.pending |= bit(sig)
	t.info[sig] = info
	p.sigFdNotifyLocked()
	deliverable := t.sigMask&bit(sig) == 0 || t.waitSet&bit(sig) != 0 || sig == sigKILL
	if deliverable {
		t.wakeLocked()
	}
	p.mu.Unlock()
	if continued {
		p.notifyParent(cldContinued, sigCONT)
	}
	if deliverable {
		p.sys.nu.Interrupt(t.nt)
	}
}

// deliverableLocked: a signal t could take now (p.mu held).
func (t *Thread) deliverableLocked() bool {
	return (t.pending|t.p.pending)&^(t.sigMask&^unblockable) != 0
}

// takeSignal removes the lowest signal t can take, its own first (0 if none).
func (t *Thread) takeSignal() (int, sigaction, sigInfo) {
	p := t.p
	p.mu.Lock()
	defer p.mu.Unlock()
	defer func() { // nothing left: blocking calls may block again, also one that
		if t.exited || t.deliverableLocked() { // runs again after this signal (BUG-0319: it gave EINTR)
			return
		}
		select {
		case <-t.sigWake:
			t.sigWake = make(chan struct{})
		default:
		}
	}()
	ready := (t.pending | p.pending) &^ (t.sigMask &^ unblockable)
	if ready == 0 {
		return 0, sigaction{}, sigInfo{}
	}
	sig := 1
	for ready&bit(sig) == 0 {
		sig++
	}
	info := p.info[sig]
	if t.pending&bit(sig) != 0 {
		t.pending &^= bit(sig)
		info = t.info[sig]
	} else {
		p.pending &^= bit(sig)
	}
	return sig, p.actions[sig], info
}

// neverRestarted are the calls Linux fails with EINTR after a handler even
// with SA_RESTART (signal(7)): poll, ppoll, pause, nanosleep, rt_sigsuspend,
// epoll_wait, epoll_pwait, and select and pselect6 after a handler
// (ERESTARTNOHAND; BUG-0069: make's pselect6 waits for its SIGCHLD).
// (FUTEX_WAIT is restarted.)
var neverRestarted = map[uint64]bool{7: true, 271: true, 34: true, 35: true, 130: true, 232: true, 281: true,
	230: true, 128: true, // clock_nanosleep and rt_sigtimedwait (W29-S01)
	23: true, 270: true, // select and pselect6 (BUG-0069)
	65: true, 220: true} // semop and semtimedop (BUG-0319)

// sysRtSigreturn's "answer" is the RAX it restored, never a result to
// restart: a context saved with -EINTR in RAX must come back as it was even
// when another signal waits (BUG-0096; Linux sets orig_ax to -1).
const sysRtSigreturn = 15

// finish answers a system call: before the thread returns to ring 3, a
// pending signal runs its handler (or its default action) first.
func (t *Thread) finish(res int64, nr uint64) {
	if t.finishLeavingReply(res, nr) {
		t.p.sys.nu.Reply(t.nt, res)
	}
}

// finishLeavingReply is finish without its plain answer: true when the
// caller must still send res (no signal ran; the thread lives), which the
// dispatcher sends with its next wait (W25-S03, quick.go).
// The calling thread is held, unanswered, while its process is stopped
// (stop.go); a stop never waits on the dispatcher.
func (t *Thread) finishLeavingReply(res int64, nr uint64) bool {
	p, s := t.p, t.p.sys
	p.mu.Lock()
	gone := t.exited
	p.mu.Unlock()
	if gone { // its process ended while the call waited: the nucleus thread is
		return false // gone, a reply would only fail (BUG-0026; ids are never reused)
	}
	if res != -int64(syscall.EINTR) { // a temporary mask's signal waits for the old mask (BUG-0069)
		p.mu.Lock()
		if t.suspended {
			t.sigMask, t.suspended = t.suspendMask, false
		}
		p.mu.Unlock()
	}
	sig, act, info := t.takeSignal()
	if sig == 0 {
		p.mu.Lock()
		if t.suspended { // nothing was delivered after all: put the mask back
			t.sigMask, t.suspended = t.suspendMask, false
		}
		p.mu.Unlock()
		if t.takeInterrupt() { // W35-S02: PTRACE_INTERRUPT; an interrupted call runs again
			var r Regs
			if s.nu.Regs(t.nt, &r, false) == nil {
				r.RAX = uint64(res)
				t.interrupted(&r, res, nr)
				go t.eventStop(r, int64(nr))
				return false
			}
		}
		if p.isStopped() { // W35-S01: the answer waits for SIGCONT
			var r Regs
			if s.nu.Regs(t.nt, &r, false) == nil {
				r.RAX = uint64(res)
				if t.holdStopped(r) {
					return false
				}
			}
		}
		return true
	}
	var r Regs
	if err := s.nu.Regs(t.nt, &r, false); err != nil {
		s.nu.Reply(t.nt, res)
		return false
	}
	r.RAX = uint64(res)
	t.interrupted(&r, res, nr) // runs again unless a handler says not (restartFor, ptracestop.go)
	if t.signal(sig, act, info, &r, int64(nr)) {
		s.nu.Reply(t.nt, int64(r.RAX))
	}
	return false
}

// deliver runs sig's handler from registers r (written back to the
// thread), or its default action. false: the process is gone.
func (t *Thread) deliver(sig int, act sigaction, info sigInfo, r *Regs) bool {
	p := t.p
	switch {
	case act.handler == sigIGN || act.handler == sigDFL && ignoredByDefault(sig):
		return t.resume(r)
	case stopsAtDefault(sig, act) && sig != sigSTOP && p.sys.orphanedGroup(p.PGID):
		return t.resume(r) // a terminal's stop in an orphaned group is dropped, as on Linux
	case stopsAtDefault(sig, act): // W35-S01: the whole process stops (stop.go)
		p.mu.Lock()
		if t.suspended { // a restarted rt_sigsuspend sets its mask again
			t.sigMask, t.suspended = t.suspendMask, false
		}
		p.mu.Unlock()
		p.groupStop(sig)
		go t.afterStop(*r)
		return false
	case act.handler == sigDFL || sig == sigKILL:
		t.dieOf(sig, info, "") // W44-S05: the thread a core starts with (coredump.go)
		return false
	}
	p.mu.Lock()
	old := t.sigMask
	if t.suspended { // rt_sigsuspend: the handler returns to the mask before the call
		old, t.suspended = t.suspendMask, false
	}
	if act.flags&saNodefer == 0 {
		t.sigMask |= bit(sig)
	}
	t.sigMask |= act.mask &^ unblockable
	if act.flags&saResethand != 0 {
		p.actions[sig] = sigaction{}
	}
	alt := altStack{t.altSP, t.altSize}
	p.mu.Unlock()
	h, err := p.pushFrame(*r, sig, act, old, info, alt, t.avxState())
	if err != nil { // no room on the stack: as Linux, the process dies
		p.exit(0, sigSEGV, fmt.Sprintf("no stack for a signal frame (signal %d, tid %d, rip %#x, rsp %#x, addr %#x, alternate %#x+%#x: %v)",
			sig, t.TID, r.RIP, r.RSP, info.addr, alt.sp, alt.size, err))
		return false
	}
	*r = h
	return t.resume(r)
}

func (t *Thread) resume(r *Regs) bool {
	if err := t.p.sys.nu.Regs(t.nt, r, true); err != nil {
		t.p.sys.log.Errorf("pid %d tid %d: registers: %v", t.p.PID, t.TID, err)
	}
	return true
}

// stopped answers an interrupt or fault stop: deliver what is pending.
func (t *Thread) stopped(fault bool, sig int, info sigInfo, rip uint64) {
	p, s := t.p, t.p.sys
	if fault {
		if t.traced() { // W35-S02: the tracer sees the fault's signal first
			var r Regs
			if s.nu.Regs(t.nt, &r, false) == nil {
				go t.signalStop(sig, info, r, -1, true)
			}
			return
		}
		p.mu.Lock()
		act, blocked := p.actions[sig], t.sigMask&bit(sig) != 0
		p.mu.Unlock()
		if act.handler == sigDFL || act.handler == sigIGN || blocked { // a fault cannot be ignored
			t.dieOf(sig, info, fmt.Sprintf("%s at %#x (rip %#x%s)", info.what, info.addr, rip, p.mem.codeAt(rip)))
			return
		}
		var r Regs
		if s.nu.Regs(t.nt, &r, false) == nil && t.deliver(sig, act, info, &r) {
			s.nu.Reply(t.nt, 0)
		}
		return
	}
	sig, act, si := t.takeSignal()
	var r Regs
	if s.nu.Regs(t.nt, &r, false) != nil {
		return
	}
	if sig != 0 && !t.signal(sig, act, si, &r, -1) {
		return
	}
	if sig == 0 && t.takeInterrupt() { // W35-S02: PTRACE_INTERRUPT of a computing thread
		go t.eventStop(r, -1)
		return
	}
	if t.holdStopped(r) { // W35-S01: another thread stopped the process
		return
	}
	s.nu.Reply(t.nt, 0)
}
