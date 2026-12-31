package proc

import (
	"encoding/binary"
	"path"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"burrow/kernel/cgroup"
	"burrow/kernel/landlock"
	"burrow/kernel/tty"
)

// Signal numbers used before W10-S04 brings the rest.
const (
	sigILL  = 4
	sigFPE  = 8
	sigSEGV = 11
	sigCHLD = 17
)

// Process is one program: its threads (thread.go), memory, descriptors,
// and its place in the process tree.
type Process struct {
	PID, PPID, PGID, SID int
	Path                 string
	sys                  *System
	mem                  *Mem
	fds                  *fdTable

	mu               sync.Mutex
	threads          map[int]*Thread // by TID
	main             *Thread         // the thread whose TID is the pid (tests, TID())
	leaving          sync.WaitGroup  // threads off the list that the nucleus still has (BUG-0282)
	brkStart, brk    uint64
	mmapNext         uint64
	cwd              string
	rootDir          atomic.Pointer[string]       // chroot(2) (W39-S01, chroot.go); nil is "/"
	pidns            *pidNS                       // the pid namespace it is in (W39-S03, pidns.go); nil is the first, never changed
	cg               atomic.Pointer[cgroup.Group] // its cgroup (W39-S04, cgcharge.go); nil: the root
	jailPtr          atomic.Pointer[Jail]         // its namespaces (W39-S02, jail.go); nil is the system's first
	umask            uint32                       // umask(2); applied from W19-S04
	nice             int                          // getpriority/setpriority (priority.go): kept, not weighed
	persona          uint32                       // personality(2) (W35-S05, personality.go): kept, read back
	rlims            map[uint64][2]uint64         // limits it set (limits.go); fork copies them
	cred             Cred                         // who it is (W19-S03, cred.go); the zero value is root
	pledge           atomic.Pointer[pledgeState]  // its promises (W38-S04, pledge.go); nil: none
	execPledge       *pledgeState                 // its execpromises (p.mu); nil: none
	unveil           *landlock.Ruleset            // unveil's rules so far (p.mu); nil: unveil never called
	wxNeeded, wxSeen bool                         // W38-S05: exempt from W^X; asked once already (wx.go)
	unveilLocked     bool                         // unveil(NULL, NULL), or a pledge without "unveil"
	auid, ses        uint32                       // login uid and session (W37-S02, loginuid.go); audit.Unset until set
	timers           [3]itimer                    // setitimer's ITIMER_REAL, _VIRTUAL, _PROF (itimer.go)
	ptimers          map[int32]*ptimer            // timer_create's, by id (posixtimer.go, W46-S03)
	cpuWatch         bool                         // a goroutine watches the CPU-time timers (itimer.go)
	ctty             *tty.TTY                     // the controlling terminal (TIOCSCTTY, ptycalls.go); nil: the console
	lostTTY          *tty.TTY                     // the console its session had until its leader ended (session.go): it may not read it
	noCtty           bool                         // none at all: setsid or TIOCNOTTY, until TIOCSCTTY (BUG-0117)
	argv, envp       []string                     // as execve gave them, for /proc/<pid>/cmdline and environ (W23-S01)
	start            time.Duration                // since boot (/proc/<pid>/stat's starttime)
	ended            cpuTimes                     // CPU time of its threads that have ended (cputime.go, W23-S02)
	final            cpuTimes                     // its own CPU time, fixed at exit before it is a zombie
	finalRSS         uint64                       // its memory at exit (wait4's ru_maxrss)
	kids             cpuTimes                     // its reaped children's CPU time, and theirs
	semAdj           map[semKey]int               // SEM_UNDO's adjustments, applied at exit (sem.go, W23-S06)
	kidsRSS          uint64

	children   map[int]*Process // live and zombie (s.mu)
	childEvent chan struct{}    // a child exited (capacity 1): init's reaper
	childGen   chan struct{}    // closed and replaced at every child exit (s.mu; BUG-0051)
	zombie     bool             // exited, waiting to be reaped (s.mu)
	exitCode   int
	termSig    int
	reason     string
	done       chan struct{}

	// signals (p.mu): actions are shared by the threads; pending here are
	// process-directed (kill), thread-directed ones are on the Thread
	actions      [nSig + 1]sigaction
	info         [nSig + 1]sigInfo
	pending      uint64
	sigFdChanged chan struct{} // closed at the next pending signal, for signalfd (signalfd.go, W41-S01)
	exited       bool

	// a group stop (stop.go, W35-S01): stopped, its signal and the channel
	// SIGCONT closes are guarded by p.mu; waitNote (cldStopped or
	// cldContinued, 0: none) and waitSig, what a waiting parent has not yet
	// been told, by s.mu
	stopped           bool
	stopSig           int
	contCh            chan struct{}
	waitNote, waitSig int

	// ptrace (W35-S02): the threads it traces, by TID (s.mu); how many of
	// its own threads are traced, and whether it may be (p.mu)
	tracees    map[int]*Thread
	execMu     sync.Mutex // BUG-0255: held while an execve chooses ids and swaps programs; taken before s.mu and p.mu
	traced     int
	undumpable bool         // PR_SET_DUMPABLE 0, a set-id execve, or changed ids
	pdeathSig  int          // PR_SET_PDEATHSIG (W38-S06, pdeath.go): sent when the parent exits
	oomAdj     atomic.Int32 // /proc/<pid>/oom_score_adj (W41-S05, oomscore.go)
	// W44-S05 (coredump.go): coredump_filter as its difference from the
	// default (so the zero value is Linux's 0x33); a dump in progress, its
	// end (p.mu), the thread and siginfo that ended the process (p.mu), and
	// whether a core was written (fixed before done is closed)
	coreFilter atomic.Uint32
	dumping    atomic.Bool
	dumpDone   chan struct{}
	dying      dyingThread
	cored      bool
	subreaper  atomic.Bool // PR_SET_CHILD_SUBREAPER (W41-S05, subreaper.go): adopts orphaned descendants
	// W41-S09 (sharevm.go): closed when a CLONE_VFORK child execs or exits
	vforkDone chan struct{}
	vforkOnce sync.Once
}

// Wait blocks until the process has exited and returns a shell's view of
// it: the exit code, or 128 + the signal that killed it (with the reason).
func (p *Process) Wait() (status int, reason string) {
	<-p.done
	if p.termSig != 0 {
		return 128 + p.termSig, p.reason
	}
	return p.exitCode, ""
}

// TermSig is the signal that ended the process (0 if it exited), once
// Wait has returned.
func (p *Process) TermSig() int { <-p.done; return p.termSig }

// waitStatus is Linux's wait4 status word.
func (p *Process) waitStatus() uint64 {
	if p.termSig != 0 && p.cored { // WCOREDUMP (W44-S05)
		return uint64(p.termSig&0x7F) | 0x80
	}
	if p.termSig != 0 {
		return uint64(p.termSig & 0x7F)
	}
	return uint64(p.exitCode&0xFF) << 8
}

// Mem is the process's memory (tests use it to stage syscall arguments).
func (p *Process) Mem() *Mem { return p.mem }

// TID is the main thread's nucleus thread (0 once it has gone).
func (p *Process) TID() uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.main == nil {
		return 0
	}
	return p.main.nt
}

// exit ends the process: every thread, memory, descriptors. It stays a
// zombie until its parent reaps it (init reaps at once); its children go
// to init.
func (p *Process) exit(code, sig int, reason string) {
	p.dumpFirst(sig) // W44-S05: a core signal writes a core; any other end waits for one
	s := p.sys
	p.mu.Lock()
	if p.exited { // two threads ending the process at once: the first wins
		p.mu.Unlock()
		return
	}
	p.exited = true
	threads := make([]*Thread, 0, len(p.threads))
	for _, t := range p.threads {
		t.exited = true
		t.wakeLocked() // a handler blocked for this thread returns, and answers nobody (BUG-0026)
		threads = append(threads, t)
	}
	p.threads = map[int]*Thread{}
	p.mu.Unlock()
	p.endThreads(threads) // their CPU time, while the nucleus still has them (W23-S02)
	p.mu.Lock()
	p.final = p.ended
	p.mu.Unlock()
	s.mu.Lock()
	for _, t := range threads {
		delete(s.byTID, t.nt)
		s.gone[t.nt] = true
	}
	s.mu.Unlock()
	for _, t := range threads {
		if err := s.nu.Kill(t.nt); err != nil && !goneAlready(err) {
			s.log.Errorf("pid %d tid %d: kill: %v", p.PID, t.TID, err)
		}
	}
	p.leaving.Wait()            // BUG-0282: and those that were ending by themselves
	for _, t := range threads { // W41-S10: robust mutexes they held, once none runs (robustexit.go)
		t.exitRobust(p.mem, p.out(t.TID))
	}
	if !p.mem.Shared() { // W41-S09: the last process in it takes its futexes away
		s.futexDrop(p.mem)
	}
	s.releaseVT(p.PID) // a crashed graphics program gives the console back (W14-S08)
	p.stopTimers()
	for _, t := range threads {
		t.clearChildTID() // BUG-0318: a process that shares its memory still tells the others
	}
	p.semExit() // SEM_UNDO (W23-S06)
	p.finalRSS = p.mem.resident()
	if err := p.mem.Close(); err != nil {
		s.log.Errorf("pid %d: free memory: %v", p.PID, err)
	}
	p.fds.release() // W41-S09: closed when no other process shares it
	p.endVfork()    // W41-S09: a vfork parent waits no more
	if reason != "" {
		s.log.Warnf("pid %d (%s) killed: %s", p.PID, path.Base(p.Path), reason)
	}
	p.untraceAll() // W35-S02: its tracees go on
	p.letGoTerminal(true)
	s.mu.Lock()
	groups := p.leavesLocked()
	p.exitCode, p.termSig, p.reason = code, sig, reason
	tracers := p.endTracedLocked(threads)
	var adopted []*Process
	reaper := p.reaperFor() // W39-S03: the namespace's init, else the kernel's
	var orphans []*Process
	var deathSigs []int
	for pid, c := range p.children {
		c.PPID = reaper.PID
		reaper.children[pid] = c
		if c.zombie {
			adopted = append(adopted, c)
		}
		if sig := c.pdeathOf(); sig != 0 && !c.zombie { // W38-S06
			orphans, deathSigs = append(orphans, c), append(deathSigs, sig)
		}
	}
	p.children = nil
	if len(adopted) > 0 { // zombies it never reaped: the reaper does it now
		reaper.childExited()
	}
	parent := s.byPID[p.PPID]
	// BUG-0136: a parent that ignores SIGCHLD (or set SA_NOCLDWAIT) never
	// waits for its children: they are reaped at once, as on Linux
	autoReap := parent != nil && !parent.zombie && parent != s.init && parent.reapsAtOnce()
	switch {
	case parent != nil && !parent.zombie && !autoReap:
		p.zombie = true
		parent.childExited()
	default:
		if autoReap {
			delete(parent.children, p.PID)
			parent.childExited() // a wait in progress sees it gone: ECHILD once none is left
		}
		delete(s.byPID, p.PID) // nobody will wait: reaped now
		p.pidSpace().drop(p.PID)
	}
	s.mu.Unlock()
	s.hangupOrphans(groups)
	sendPdeath(orphans, deathSigs, p.PID)
	notifyAdopted(reaper, adopted) // W41-S05 (subreaper.go)
	p.endNamespace()               // W39-S03: an init takes its namespace with it
	g := p.cgroupOf()              // W39-S04: its task leaves the group's count
	g.Tree().UnchargePids(g, 1)
	for _, t := range threads { // BUG-0147: and every other thread it still had
		if t.TID != p.PID {
			p.pidSpace().drop(t.TID)
			g.Tree().UnchargePids(g, 1)
		}
	}
	g.Tree().Leave(p.PID, g)
	dropThreadNets(threads) // W41-S07 (threadnet.go); p.threads was emptied above
	p.netNS().leave()       // W39-S06: the last one out ends a namespace of its own
	close(p.done)
	how, status := int32(cldExited), int32(p.exitCode)
	if p.termSig != 0 {
		how, status = int32(p.killedCode()), int32(p.termSig)
	}
	if parent != nil {
		parent.send(sigCHLD, chldInfo(p, int32(parent.out(p.PID)), how, status))
	}
	for _, tr := range tracers { // W35-S02: a tracer that is not the parent hears too
		if tr != parent {
			tr.send(sigCHLD, chldInfo(p, int32(tr.out(p.PID)), how, status))
		}
	}
}

const (
	wNoHang   = 1
	wUntraced = 2 // wait4's name for WSTOPPED (W35-S01)
	// execve's arguments and environment as Linux's with an 8 MiB stack
	// (BUG-0070): all strings and their pointers within a quarter of the
	// stack, each string within MAX_ARG_STRLEN. busybox's Kbuild passes
	// sed every source file at once.
	maxExecSize   = 2 << 20
	maxExecString = 128 << 10
)

// wait4(pid, status, options, rusage): pid > 0 that child, -1 any child,
// 0 any in our group, < -1 any in group -pid. Blocks unless WNOHANG.
func (t *Thread) wait4(pid int64, statusVA, options, rusageVA uint64) int64 {
	p := t.p
	if uint32(options)&^uint32(wNoHang|wUntraced|wContinued|wKernelFlags) != 0 { // BUG-0318
		return -int64(syscall.EINVAL)
	}
	switch { // W39-S03: the caller's numbers; one it cannot see is no child of its
	case pid > 0:
		if pid = int64(p.in(int(pid))); pid == 0 {
			return -int64(syscall.ECHILD)
		}
	case pid < -1:
		if pid = -int64(p.in(int(-pid))); pid == 0 {
			return -int64(syscall.ECHILD)
		}
	}
	want := uint64(wExited) | options&wUntraced | options&wContinued // W35-S01
	w, e := t.waitChild(func(c *Process, id int) bool {
		return !(pid > 0 && int64(id) != pid || pid == 0 && c.PGID != p.PGID || pid < -1 && int64(c.PGID) != -pid)
	}, want, options&wNoHang != 0, false)
	found := w.c
	if found == nil {
		return e // -ECHILD, -EINTR, or 0 for WNOHANG
	}
	if err := p.childUsage(found, rusageVA); err != nil {
		return errno(err)
	}
	if statusVA != 0 {
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], uint32(w.status())) // all of it: ptrace's events are bits 16-23 (W35-S02)
		if err := p.mem.CopyOut(statusVA, b[:]); err != nil {
			return errno(err)
		}
	}
	return int64(w.seen) // W39-S03: as the waiter names it
}
