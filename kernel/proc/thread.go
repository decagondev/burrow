package proc

// thread.go - one thread of a process (W12-S01): what Linux keeps per
// thread. A process has one Thread per nucleus thread; the main thread's
// TID is the pid, others take TIDs from the same number space. A thread's
// signal state is guarded by its process's mu. Handlers that need the
// calling thread (signals, TLS, exit, clone, blocking calls that a signal
// interrupts) are thandlers in ttable; the rest take the Process.
// Docs: docs/04-plan/waves/WAVE-12-ports.md.

import (
	"encoding/binary"
	"errors"
	"sync/atomic"
	"syscall"
	"time"
)

// Thread is one thread of a process.
type Thread struct {
	start     time.Duration // since boot: its task's starttime (W48-S04)
	name      string        // its comm (comm.go); "" is the program's base name
	p         *Process
	nt        uint64 // the nucleus thread
	TID       int    // the Linux thread id
	threadNet        // W41-S07: its own network namespace (threadnet.go)

	// guarded by p.mu
	sigMask     uint64 // blocked signals
	pending     uint64 // thread-directed signals (tgkill)
	info        [nSig + 1]sigInfo
	sigWake     chan struct{} // closed while a signal for this thread is deliverable
	waitSet     uint64        // rt_sigtimedwait: blocked signals that still wake it (sigwait.go)
	suspendMask uint64        // rt_sigsuspend: the mask to return to
	suspended   bool
	fs          uint64 // TLS base
	altSP       uint64 // sigaltstack: base and size (size 0: none)
	altSize     uint64
	clearTID    uint64 // set_tid_address / CLONE_CHILD_CLEARTID
	robustList  uint64 // set_robust_list's head (robust.go, W24-S02)
	affinity    uint64 // sched_setaffinity's CPUs, 0 = every one (affinity.go)
	exited      bool

	// ptrace (W35-S02, ptrace.go): a stop held for the tracer, a
	// PTRACE_INTERRUPT not yet taken and the debug registers, and since
	// S03 how it was let go (ptracesys.go) and its events (ptraceevent.go),
	// guarded by p.mu; the rest by s.mu
	tstop          *traceStop
	interruptAsked bool
	debugRegs      [8]uint64     // u_debugreg as POKEUSER left them (none are armed)
	sysTrace       bool          // PTRACE_SYSCALL: stops at every call's entry and exit
	stepping       bool          // PTRACE_SINGLESTEP: a stop after each instruction
	forcedTF       bool          // TF is the tracer's, hidden from GETREGS (Linux's TIF_FORCED_TF)
	eventMsg       uint64        // PTRACE_GETEVENTMSG: the last event's pid, tid or status
	stopGen        chan struct{} // the group stop (p.contCh) its tracer has seen
	traceExit      int           // s.mu: the wait status of a thread that exited alone
	tracer         *Process      // nil: not traced
	tracerCred     Cred          // the tracer's when it attached (BUG-0255)
	seized         bool          // PTRACE_SEIZE: no SIGSTOP at attach, PTRACE_INTERRUPT works
	options        uint64        // PTRACE_SETOPTIONS
	traceNote      int           // a stop's wait status its tracer has not been told (0: none)
	traceGone      bool          // its process ended and the tracer has not been told

	sec     atomic.Pointer[secState] // seccomp's mode and chain (seccomp.go, W38-S02); nil: none
	inNr    atomic.Int64             // the system call in flight, -1 for none (dump.go)
	inSince atomic.Int64             // when it began, Unix nanoseconds
	futexAt atomic.Uint64            // the word a FUTEX_WAIT sleeps on, 0 for none (dump.go)
	futexIs atomic.Uint32            // the value it slept on
	calls   atomic.Int64             // calls made so far (dump.go: a thread spinning on one)
	lastNr  atomic.Int64             // the last call answered and its result
	lastRes atomic.Int64
	recent  [recentCalls]atomic.Int64 // the last calls, nr<<48 | result's low 48 bits (dump.go)
	recentN atomic.Uint64
	woken   bool         // the call in flight ended for a wake-up (takeSignal; its own goroutine's)
	timed   timedCall    // restart.go: the call in flight waits for a time; only its own
	again   timedCall    // goroutine touches these. again: that call, about to run once more
	slackNs atomic.Int64 // prctl's timer slack, 0: the default (timerslack.go, W45-S03)
}

// thandler is a system call that needs the calling thread.
type thandler func(t *Thread, a [6]uint64) (res int64, exited bool)

var ttable = map[uint64]thandler{}

// addThread makes nucleus thread nt thread tid of p and publishes it
// (s.mu held).
func (p *Process) addThread(nt uint64, tid int) *Thread {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.addThreadLocked(nt, tid)
}

// addThreadLocked is addThread with p.mu held too.
func (p *Process) addThreadLocked(nt uint64, tid int) *Thread {
	t := &Thread{p: p, nt: nt, TID: tid, sigWake: make(chan struct{}), start: time.Since(bootTime)}
	t.inNr.Store(-1)
	p.threads[tid] = t
	if tid == p.PID {
		p.main = t
	}
	p.sys.byTID[nt] = t
	delete(p.sys.gone, nt) // a reused nucleus thread number is live again
	return t
}

// ending says that t, or its process, is being ended by another thread.
func (t *Thread) ending() bool {
	t.p.mu.Lock()
	defer t.p.mu.Unlock()
	return t.exited || t.p.exited
}

// startBeside starts thread tid of t's process from r (s.mu held), unless
// the process, or t, is being ended by another thread. An exit takes the
// list of threads to kill under p.mu, so one is either on that list or never
// started: BUG-0343's ran on in the process's memory, which then could not
// be freed. EINTR is an answer nobody reads.
func (t *Thread) startBeside(tid int, r *Regs) (*Thread, error) {
	p := t.p
	p.mu.Lock()
	defer p.mu.Unlock()
	if t.exited || p.exited {
		return nil, syscall.EINTR
	}
	nt, err := p.sys.nu.StartThreadFrom(p.mem.Space(), r)
	if err != nil {
		return nil, err
	}
	return p.addThreadLocked(nt, tid), nil
}

// cancel is closed when a signal interrupts t's blocking calls (EINTR).
func (t *Thread) cancel() <-chan struct{} {
	t.p.mu.Lock()
	defer t.p.mu.Unlock()
	return t.sigWake
}

// wakeLocked closes sigWake once (p.mu held); takeSignal makes a new one.
func (t *Thread) wakeLocked() {
	select {
	case <-t.sigWake:
	default:
		close(t.sigWake)
	}
}

// syscall runs one call for t: every path (handle, quick, a traced call)
// comes here, so audit sees them all (W37-S02, audit.go).
func (t *Thread) syscall(nr uint64, a [6]uint64) (int64, bool) {
	if pl := t.p.pledge.Load(); pl != nil { // W38-S04: the process's promises (pledge.go)
		if v := t.pledgeCheck(pl, nr, a); !v.run {
			return v.res, v.exited
		}
	}
	if t.sec.Load() != nil { // W38-S02: the thread's seccomp chain decides first (secdecide.go)
		v := t.seccompCheck(nr, a)
		if !v.run {
			return v.res, v.exited
		}
		nr, a = v.nr, v.args
	}
	if l := t.p.sys.audit; l != nil && l.MayWant(nr) {
		return t.audited(nr, a)
	}
	return t.run(nr, a)
}

// run is the call itself.
func (t *Thread) run(nr uint64, a [6]uint64) (int64, bool) {
	t.timed.until = 0
	if h, found := ttable[nr]; found {
		return h(t, a)
	}
	h, found := table[nr]
	if !found {
		t.p.sys.unknown(t.p, nr)
		return ok(-int64(syscall.ENOSYS))
	}
	return h(t.p, a)
}

// live lists p's threads that have not exited.
func (p *Process) live() []*Thread {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]*Thread, 0, len(p.threads))
	for _, t := range p.threads {
		if !t.exited {
			out = append(out, t)
		}
	}
	return out
}

func sysGettidFn(t *Thread, _ [6]uint64) (int64, bool) { return ok(int64(t.p.out(t.TID))) }

// set_tid_address: where to write 0 and wake a futex when t exits.
func sysSetTidAddressFn(t *Thread, a [6]uint64) (int64, bool) {
	t.p.mu.Lock()
	t.clearTID = a[0]
	t.p.mu.Unlock()
	return ok(int64(t.p.out(t.TID)))
}

// exitThread ends t alone (exit(2)); the last thread to go ends the process.
func (t *Thread) exitThread(code int) {
	p, s := t.p, t.p.sys
	p.mu.Lock()
	t.exited = true
	last := true
	for _, o := range p.threads {
		last = last && o.exited
	}
	p.mu.Unlock()
	if last {
		p.exit(code, 0, "")
		return
	}
	t.threadGone(code)                // W35-S03: its tracer hears (ptraceevent.go)
	t.exitRobust(p.mem, p.out(t.TID)) // W41-S10: robust mutexes it held (robustexit.go)
	t.setNet(nil)                     // W41-S07: its own network namespace, if any
	t.tellClearTID()                  // CLONE_CHILD_CLEARTID: pthread_join waits on this word
	s.mu.Lock()
	delete(s.byTID, t.nt)
	s.gone[t.nt] = true
	s.mu.Unlock()
	p.endThreads([]*Thread{t}) // its CPU time stays the process's (W23-S02)
	p.mu.Lock()
	_, held := p.threads[t.TID] // BUG-0147: exit or execve may have taken it, and its pid with it
	delete(p.threads, t.TID)
	if held { // BUG-0282: whoever frees the memory waits for the kill below
		p.leaving.Add(1)
		defer p.leaving.Done()
	}
	p.mu.Unlock()
	if held && t.TID != p.PID {
		p.pidSpace().drop(t.TID)                          // W39-S03
		p.cgroupOf().Tree().UnchargePids(p.cgroupOf(), 1) // W39-S04
	}
	if err := s.nu.Kill(t.nt); err != nil && !goneAlready(err) {
		s.log.Errorf("pid %d tid %d: kill: %v", p.PID, t.TID, err)
	}
}

// goneAlready says a kill found its thread gone: the thread's own exit and
// its process's exit both kill it, and the second to arrive after the first
// has finished finds nothing to kill (W45-S03: jtreg's JVMs logged it as an
// ERROR some fifty times a run). Any other error still matters.
func goneAlready(err error) bool { return errors.Is(err, syscall.ESRCH) }

func sysExitThreadFn(t *Thread, a [6]uint64) (int64, bool) {
	t.exitEvent(int(a[0]&0xFF)<<8, 60) // W35-S03: PTRACE_EVENT_EXIT first
	t.exitThread(int(a[0] & 0xFF))
	return 0, true
}

func sysExitGroupFn(t *Thread, a [6]uint64) (int64, bool) {
	t.exitEvent(int(a[0]&0xFF)<<8, 231)
	t.p.exit(int(a[0]&0xFF), 0, "")
	return 0, true
}

// sched_yield: the nucleus schedules ring-3 threads; answering is a yield.
func sysSchedYieldFn(*Thread, [6]uint64) (int64, bool) { return ok(0) }

func init() {
	for nr, h := range map[uint64]thandler{
		60: sysExitThreadFn, 231: sysExitGroupFn, 186: sysGettidFn, 218: sysSetTidAddressFn,
		24: sysSchedYieldFn,
	} {
		ttable[nr] = h
	}
}

const (
	archSetGS = 0x1001 // W52-S06, BUG-0245: Firefox's wasm2c sandboxes ("segue")
	archSetFS = 0x1002
	archGetFS = 0x1003
	archGetGS = 0x1004
	prSetName = 15 // prctl options
	prGetName = 16
)

func sysArchPrctlFn(t *Thread, a [6]uint64) (int64, bool) {
	p := t.p
	switch a[0] {
	case archSetFS:
		if err := p.sys.nu.SetFS(t.nt, a[1]); err != nil {
			return ok(errno(err))
		}
		p.mu.Lock()
		t.fs = a[1]
		p.mu.Unlock()
		return ok(0)
	case archGetFS:
		p.mu.Lock()
		fs := t.fs
		p.mu.Unlock()
		var b [8]byte
		binary.LittleEndian.PutUint64(b[:], fs)
		return ok(errno(p.mem.CopyOut(a[1], b[:])))
	case archSetGS, archGetGS:
		return ok(t.archGS(a[0] == archSetGS, a[1]))
	}
	return ok(-int64(syscall.EINVAL))
}

// archGS sets the calling thread's GS base to v, or stores it at address
// v. It is in the thread's registers (struct uregs), so fork, clone and
// signals keep it and execve clears it, as on Linux; a base that is not a
// user address is -EPERM, as Linux answers one it cannot load.
func (t *Thread) archGS(set bool, v uint64) int64 {
	var r Regs
	if err := t.p.sys.nu.Regs(t.nt, &r, false); err != nil {
		return errno(err)
	}
	if !set {
		var b [8]byte
		binary.LittleEndian.PutUint64(b[:], r.GSBase)
		return errno(t.p.mem.CopyOut(v, b[:]))
	}
	if v >= UserTop {
		return -int64(syscall.EPERM)
	}
	r.GSBase = v
	return errno(t.p.sys.nu.Regs(t.nt, &r, true))
}
