package proc

import (
	"fmt"
	"io"
	"io/fs"
	"path"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"burrow/kernel/audit"
	"burrow/kernel/cgroup"
	"burrow/kernel/klog"
	"burrow/kernel/netstack"
	"burrow/kernel/random"
	"burrow/kernel/tty"
	"burrow/kernel/vfs"
	"burrow/kernel/vt"

	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

// System is the set of processes and the one dispatcher that serves their
// system calls: every request from the nucleus queue is handled in its own
// goroutine (a slow read or a wait4 never holds up another process).
type System struct {
	nu        Nucleus
	randomize atomic.Bool  // W38-S05: random layouts at execve (layout.go)
	wx        atomic.Int32 // W38-S05: W^X's mode (wx.go)
	vdso      Vdso         // the vDSO's frames (W25-S02)
	files     fs.FS
	console   io.Writer
	log       *klog.Logger
	names     sockNames  // bound Unix socket names (socknames.go)
	written   written    // regular files' contents while open for writing (wshare.go)
	locks     lockTable  // record locks (locks.go)
	flocks    flockTable // whole-file locks (flock.go, W43-S02)
	fifos     fifoTable  // open named pipes (fifo.go)
	watches   watchTable // inotify watches (inotifywatch.go)

	mu        sync.Mutex
	byTID     map[uint64]*Thread  // live threads, by nucleus thread
	gone      map[uint64]bool     // threads ended while a request of theirs may still be queued
	byPID     map[int]*Process    // live processes and zombies
	nextPID   int                 // pids and tids share one number space
	reported  map[uint64]bool     // unknown syscall numbers already logged
	tty       *tty.TTY            // the controlling terminal (SetTerminal), or nil
	ptys      map[int]*tty.Master // open pseudo-terminal pairs by number (ptycalls.go)
	ptyAttrs  map[int]*ptyAttr    // their slaves' owners and modes (ptyowner.go)
	net       *stack.Stack        // TCP/IP for inet sockets (W17-S03; nil: none)
	rootJail  *Jail               // the first jail: the tree, uname's names, the IPC objects (jail.go, W39-S02)
	vt        *vt.VT              // its keyboard and display modes (SetVT), or nil
	init      *Process            // pid 1 (kernel-side, no thread)
	loadAvg   [3]float64          // 1, 5 and 15 minutes (procsource.go, W23-S01)
	power     func(cmd uint32)    // restart or power off (reboot.go, W28-S04), or nil
	cache     PageCache           // the page cache (SetPageCache, W33-S01), or nil
	audit     *audit.Log          // the security record (SetAudit, W37-S02), or nil
	setClock  func(time.Time)     // moves the wall clock (SetClock, W37-S05), or nil
	fsTypes   map[string]FSMaker  // what mount(2) may make (AddFSType, W39-S01)
	cgTree    *cgroup.Tree        // cgroup v2 (W39-S04, cgcharge.go)
	cgOnce    sync.Once
	slots     cpuSlots  // the cpu groups\' nucleus slots (W39-S05, cgcpu.go)
	netOnce   sync.Once // W39-S06 (netns.go): the first network namespace
	firstNet  *netNS
	cards     *netstack.Stack // W42-S02: the kernel's cards (rtnlnotify.go); nil in host tests
	vethHome  sync.Mutex
	vethHomes map[*netstack.VethEnd]*netNS // where each veth end is attached

	futexMu sync.Mutex
	futexes map[futexKey][]*futexWaiter // futex.go
}

// NewSystem: programs are read from files; fds 0-2 are the console.
// PID 1 is init, kept by the kernel itself (no thread): it adopts orphans
// and reaps every child of its own as soon as it exits.
func NewSystem(nu Nucleus, files fs.FS, console io.Writer, log *klog.Logger) *System {
	s := &System{nu: nu, files: files, console: console, log: log, rootJail: newRootJail(files),
		byTID: map[uint64]*Thread{}, gone: map[uint64]bool{}, byPID: map[int]*Process{}, nextPID: 1, reported: map[uint64]bool{},
		futexes: map[futexKey][]*futexWaiter{}}
	if v, err := nu.Vdso(); err == nil {
		s.vdso = v // W25-S02: mapped into every program (vdso.go)
	}
	s.init = s.newProcess("init", nil, &fdTable{fds: map[int]fd{}})
	s.init.PGID, s.init.SID = 1, 1
	s.init.argv = []string{"init"}
	s.byPID[1] = s.init
	go s.reap()
	return s
}

// reap is init's loop: wait for children forever, never keeping a zombie.
func (s *System) reap() {
	for range s.init.childEvent {
		s.mu.Lock()
		for pid, c := range s.init.children {
			if c.zombie {
				delete(s.init.children, pid)
				delete(s.byPID, pid)
				c.pidSpace().drop(pid) // W39-S03
			}
		}
		s.mu.Unlock()
	}
}

// Info is one row of the process table (the console's ps).
type Info struct {
	PID, PPID, PGID int
	State, Path     string
}

// Processes lists the process table in pid order.
func (s *System) Processes() []Info {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Info, 0, len(s.byPID))
	for pid := 1; len(out) < len(s.byPID) && pid < s.nextPID; pid++ {
		p, ok := s.byPID[pid]
		if !ok {
			continue
		}
		state := "running"
		switch {
		case p == s.init:
			state = "kernel"
		case p.zombie:
			state = "zombie"
		case p.isStopped():
			state = "stopped"
		}
		out = append(out, Info{p.PID, p.PPID, p.PGID, state, p.Path})
	}
	return out
}

// The mmap area grows up from here (MEMORY_MAP.md: user mmap space).
const mmapBase = 0x1000_0000_0000

// image is a program loaded into a fresh Mem, ready to start.
type image struct {
	mem       *Mem
	entry, sp uint64
	end       uint64
	wxNeeded  bool // W38-S05
}

// prepare loads the ELF in data with its entry stack into a new Mem; id
// goes into the auxiliary vector.
func (s *System) prepare(file string, prog io.ReaderAt, argv, envp []string, id AuxIDs, fixed bool, root string, files fs.FS) (*image, error) {
	mem, err := NewMem(s.nu)
	if err != nil {
		return nil, err
	}
	if s.randomize.Load() && !fixed { // W38-S05: kargs norandmaps, ADDR_NO_RANDOMIZE
		mem.Layout = RandomLayout()
	}
	img, err := LoadELF(mem, prog)
	if err == nil && img.Interp != "" { // dynamic: the loader starts first (W18-S05)
		err = s.loadInterp(mem, &img, root, files)
	}
	if err == nil {
		err = mem.Reserve(mem.Layout.StackTop-StackSize, StackSize, ProtWrite, false) // demand-zero (BUG-0043)
	}
	if err == nil {
		id.Sysinfo, err = s.mapVdso(mem) // W25-S02: AT_SYSINFO_EHDR
	}
	var sp uint64
	if err == nil {
		var rnd [16]byte
		random.Kernel.Read(rnd[:]) // W37-S01: the same generator as getrandom
		if len(argv) == 0 {
			argv = []string{file}
		}
		sp, err = BuildStack(mem, img, argv, envp, rnd, id)
	}
	if err != nil {
		mem.Close()
		return nil, err
	}
	start := img.Entry
	if img.Start != 0 {
		start = img.Start
	}
	return &image{mem: mem, entry: start, sp: sp, end: img.End + mem.Layout.BrkGap, wxNeeded: img.WXNeeded}, nil
}

// Spawn loads the program at file (an io/fs path) and starts it as a
// child of init (which reaps it); Process.Wait reports how it ended.
func (s *System) Spawn(file string, argv, envp []string) (*Process, error) {
	prog, _, err := s.openProgram(s.files, file)
	if err != nil {
		return nil, err
	}
	im, err := s.prepare("/"+file, prog, argv, envp, AuxIDs{}, false, "/", s.files) // root
	if err != nil {
		return nil, err
	}
	p := s.newProcess("/"+file, im.mem, s.stdio())
	p.brkStart, p.brk, p.mmapNext = im.end, im.end, im.mem.Layout.MmapBase
	p.wxNeeded = im.wxNeeded
	if len(argv) == 0 {
		argv = []string{"/" + file}
	}
	p.argv, p.envp = argv, envp
	p.PGID, p.SID, p.PPID = p.PID, p.PID, 1
	s.mu.Lock() // registered before it can make its first call
	defer s.mu.Unlock()
	s.init.children[p.PID] = p
	tid, err := s.nu.StartThread(im.mem.Space(), im.entry, im.sp, 0)
	if err != nil {
		delete(s.init.children, p.PID)
		im.mem.Close()
		return nil, err
	}
	s.register(p, tid)
	return p, nil
}

func (s *System) newProcess(file string, mem *Mem, fds *fdTable) *Process {
	p := &Process{PID: s.newID(), Path: file, sys: s, mem: mem, fds: fds, mmapNext: mmapBase,
		cwd: "/", umask: defaultUmask, children: map[int]*Process{}, childEvent: make(chan struct{}, 1), childGen: make(chan struct{}), done: make(chan struct{}),
		threads: map[int]*Thread{}, start: time.Since(bootTime), auid: audit.Unset, ses: audit.Unset}
	fds.onClose = s.lockCloser(p.PID)
	return p
}

// lockCloser is a process's close hook: closing any descriptor of a file
// drops the process's record locks on it (BUG-0048).
func (s *System) lockCloser(pid int) func(*file) {
	return func(f *file) {
		if f.path != "" {
			s.locks.drop(pid, f.path)
		}
	}
}

// newID hands out the next pid or tid.
func (s *System) newID() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.nextPID
	s.nextPID++
	return id
}

// register publishes p with its main thread, nucleus thread nt (s.mu held).
func (s *System) register(p *Process, nt uint64) *Thread {
	s.byPID[p.PID] = p
	g := p.cgroupOf() // W39-S04: in its group, one task (a fork asked CanChargePids first)
	g.Tree().Move(p.PID, nil, g)
	g.Tree().ForcePids(g, 1)
	p.placeThread(nt) // W39-S05: a forked child in its parent's cpu group
	p.netNS().enter() // W39-S06: one more process in its network namespace
	return p.addThread(nt, p.PID)
}

// Serve runs the dispatcher until the nucleus refuses to wait.
func (s *System) Serve() error {
	go s.sampleLoad() // /proc/loadavg and sysinfo's loads (W23-S01)
	buf := make([]Request, 16)
	var owed reply // W25-S03: an answer to send with the next wait
	for {
		n, err := s.wait(buf, &owed)
		if err != nil {
			return err
		}
		started := false
		for _, r := range buf[:n] {
			if !s.quick(r, &owed) { // W25-S03: calls that never block are answered here
				go s.handle(r)
				started = true
			}
		}
		// Let the handlers run before blocking again (BUG-0014): Wait is a
		// blocking syscall that keeps this M's P, so with one P a handler
		// queued now would wait for sysmon to take the P back (2 ms).
		if started {
			runtime.Gosched()
		}
	}
}

func (s *System) handle(r Request) {
	s.mu.Lock()
	t, late := s.byTID[r.TID], s.gone[r.TID]
	s.mu.Unlock()
	if t == nil && late {
		// Asked just before its process (or the thread itself) ended: drop it.
		// Whoever marked it gone (exit, execve, its own exit) kills it; a second
		// Kill here raced that one in the nucleus and hung it (BUG-0023).
		return
	}
	if t == nil {
		s.log.Errorf("request from unknown thread %d (nr %#x)", r.TID, r.Nr)
		s.nu.Kill(r.TID)
		return
	}
	switch {
	case r.Nr == InterruptNr: // stopped so that a pending signal can run
		t.stopped(false, 0, sigInfo{}, 0)
		return
	case r.IsFault() && r.Vector() == 14 && (r.Args[2]&pfPresent == 0 || r.Args[2]&pfWrite != 0):
		// not present: a first touch; present and written: maybe a
		// copy-on-write page (W18-S01). FaultIn tells which.
		switch t.p.mem.FaultIn(r.Args[0], r.Args[2]&pfWrite != 0) {
		case FaultResume:
			s.nu.Reply(t.nt, 0) // a first touch of demand-zero memory: resume
			return
		case FaultNoMem: // as Linux's OOM killer would, but only the one asking
			t.p.exit(0, sigKILL, fmt.Sprintf("out of memory at %#x (rip %#x)", r.Args[0], r.Args[1]))
			return
		}
		sig, what := faultSignal(r.Vector())
		t.stopped(true, sig, sigInfo{signo: int32(sig), code: siKernel, addr: r.Args[0], what: what}, r.Args[1])
		return
	case r.IsFault():
		sig, what := faultSignal(r.Vector())
		code := int32(siKernel)
		addr := r.Args[0]
		if r.Vector() == 1 { // a #DB: its DR6 in the address's place (W35-S06), si_addr the RIP
			code, addr = t.debugTrap(r.Args[0]), r.Args[1] // TRAP_HWBKPT or TRAP_TRACE (W35-S03)
		}
		t.stopped(true, sig, sigInfo{signo: int32(sig), code: code, addr: addr, what: what}, r.Args[1])
		return
	}
	if t.p.isTraced() { // W35-S03: syscall stops and single steps (ptracesys.go)
		t.tracedCall(r)
		return
	}
	t.enter(r.Nr)
	res, exited := t.syscall(r.Nr, r.Args)
	t.leave(res)
	if !exited {
		t.finish(res, r.Nr) // a pending signal runs before the thread returns
	}
}

// Page fault error code bits (args[2] of a #PF request).
const (
	pfPresent = 1 << 0 // the page was there: a protection fault
	pfWrite   = 1 << 1
)

// faultSignal maps an exception vector to the signal Linux would deliver.
func faultSignal(vector uint64) (int, string) {
	switch vector {
	case 0:
		return sigFPE, "divide error"
	case 1, 3: // W35-S02: a single step (#DB) and int3 (#BP)
		return sigTRAP, "trace trap"
	case 6:
		return sigILL, "invalid opcode"
	case 14:
		return sigSEGV, "page fault"
	case 13:
		return sigSEGV, "general protection fault"
	}
	return sigSEGV, fmt.Sprintf("exception %d", vector)
}

// unknown logs a syscall number once per boot.
func (s *System) unknown(p *Process, nr uint64) {
	s.mu.Lock()
	first := !s.reported[nr]
	s.reported[nr] = true
	s.mu.Unlock()
	if first {
		s.log.Warnf("pid %d (%s): unimplemented syscall %d", p.PID, path.Base(p.Path), nr)
	}
}

// loadInterp loads img's interpreter (an absolute path, under root: the
// process's root directory, W39-S01) into mem.
func (s *System) loadInterp(mem *Mem, img *Image, root string, files fs.FS) error {
	if !strings.HasPrefix(img.Interp, "/") {
		return fmt.Errorf("elf: interpreter %q is not an absolute path", img.Interp)
	}
	name := img.Interp[1:]
	if r, isR := files.(resolver); isR { // BUG-0140: links on the way (glibc's /lib64 -> lib) at "/" too
		res, err := r.ResolveAs(path.Join(root, img.Interp), true, vfs.Caller{Root: vfs.Clean(root)}, nil)
		if err != nil {
			return fmt.Errorf("elf: interpreter %s: %w", img.Interp, syscall.Errno(-errno(err)))
		}
		name = res
	}
	r, _, err := s.openProgram(files, name)
	if err != nil { // BUG-0068: a missing loader is ENOENT (as on Linux), not ENOEXEC
		return fmt.Errorf("elf: interpreter %s: %w", img.Interp, syscall.Errno(-errno(err)))
	}
	img.Base, img.Start, err = LoadInterp(mem, r)
	return err
}
