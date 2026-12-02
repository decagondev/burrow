package proc

// pidns.go - pid namespaces (W39-S03): inside the kernel every process and
// thread keeps its one global number (pids and tids share one space, as
// before); a pid namespace gives each process and thread made in it, or
// in one below it, a number of its own, from 1, and keeps both ways
// between its numbers and the global ones. Every number that crosses to
// a program (getpid, getppid, gettid, fork's answer, wait's, siginfo's
// si_pid, process groups and sessions, SO_PEERCRED, /proc) goes out
// through the caller's namespace (out: 0 for a process it cannot see), and
// every number a program gives (kill, wait4, setpgid, ptrace, ...) comes
// in through it (in: 0 when nothing there has it). A namespace's first
// process is its init: orphans of the namespace are its children, it
// ignores signals from inside that it has no handler for, and when it
// ends every process in the namespace is killed. PIT-161: a number that
// skips this is a leak. Docs: docs/04-plan/waves/WAVE-39-jails.md.

import (
	"encoding/binary"
	"sync"
	"syscall"
)

const maxPidLevel = 32 // as Linux's MAX_PID_NS_LEVEL

type pidNS struct {
	id     uint64
	parent *pidNS // nil for the first one
	level  int    // 0 for the first one, whose numbers are the global ones

	mu       sync.Mutex
	last     int         // the last number handed out here
	toGlobal map[int]int // this namespace's numbers to the global ones
	toLocal  map[int]int // and back
	init     *Process    // its pid 1 (nil until made, and for the first one)
	owner    *userNS     // W41-S08: the user namespace that owns it; nil: the initial one
	dying    bool        // its init ended: no process may join it
}

var firstPidNS = &pidNS{id: 4026531836}

// newPidNS is a namespace below parent (nil: the first).
func newPidNS(parent *pidNS) *pidNS {
	if parent == nil {
		parent = firstPidNS
	}
	return &pidNS{id: lastNS.Add(1), parent: parent, level: parent.level + 1,
		toGlobal: map[int]int{}, toLocal: map[int]int{}}
}

// under says whether ns is n or below it.
func (ns *pidNS) under(n *pidNS) bool {
	for ; ns != nil; ns = ns.parent {
		if ns == n {
			return true
		}
	}
	return n == firstPidNS
}

// local is the number global has here, 0 when it has none (nil and the
// first namespace: the global number itself).
func (ns *pidNS) local(global int) int {
	if ns == nil || ns.level == 0 || global <= 0 {
		return global
	}
	ns.mu.Lock()
	defer ns.mu.Unlock()
	return ns.toLocal[global]
}

// global is the global number of n here, 0 when nothing has it.
func (ns *pidNS) global(n int) int {
	if ns == nil || ns.level == 0 || n <= 0 {
		return n
	}
	ns.mu.Lock()
	defer ns.mu.Unlock()
	return ns.toGlobal[n]
}

// add numbers global in ns and every namespace above it but the first;
// false when one of them is dying.
func (ns *pidNS) add(global int) bool {
	for n := ns; n != nil && n.level > 0; n = n.parent {
		n.mu.Lock()
		if n.dying {
			n.mu.Unlock()
			ns.drop(global)
			return false
		}
		n.last++
		n.toGlobal[n.last], n.toLocal[global] = global, n.last
		n.mu.Unlock()
	}
	return true
}

// drop forgets global in ns and every namespace above it.
func (ns *pidNS) drop(global int) {
	for n := ns; n != nil && n.level > 0; n = n.parent {
		n.mu.Lock()
		if l, ok := n.toLocal[global]; ok {
			delete(n.toLocal, global)
			delete(n.toGlobal, l)
		}
		n.mu.Unlock()
	}
}

// kids is where j's holder p makes its children: pid_for_children.
func (j *Jail) kids(p *Process) *pidNS {
	if j.pid != nil {
		return j.pid
	}
	return p.pidSpace()
}

// space is the pid namespace p is in.
func (p *Process) pidSpace() *pidNS {
	if p.pidns != nil {
		return p.pidns
	}
	return firstPidNS
}

// out is a global pid, tid, process group or session as p names it.
func (p *Process) out(global int) int { return p.pidSpace().local(global) }

// in is a pid p named as the global one (0: none in p's namespace).
func (p *Process) in(n int) int { return p.pidSpace().global(n) }

// lookPID is the process p calls n, or nil (s.mu held).
func (p *Process) lookPID(n int) *Process {
	g := p.in(n)
	if g == 0 {
		return nil
	}
	return p.sys.byPID[g]
}

// isNSInit says whether p is its namespace's init.
func (p *Process) isNSInit() bool {
	ns := p.pidSpace()
	ns.mu.Lock()
	defer ns.mu.Unlock()
	return ns.level > 0 && ns.init == p
}

// nsPIDs are p's numbers from the first namespace down to its own (NSpid).
func (p *Process) nsPIDs(global int) []int {
	var out []int
	for n := p.pidSpace(); n != nil; n = n.parent {
		out = append([]int{n.local(global)}, out...)
		if n.level == 0 {
			break
		}
	}
	return out
}

// claimInit makes c the namespace's init when it has none yet.
func (ns *pidNS) claimInit(c *Process) {
	if ns.level == 0 {
		return
	}
	ns.mu.Lock()
	if ns.init == nil {
		ns.init = c
	}
	ns.mu.Unlock()
}

// newJail is p's jail with new parts for flags (W39-S02's with, and a pid
// namespace below p's for CLONE_NEWPID: its first child is its init).
func (p *Process) newJail(flags uint64, owner *userNS) (*Jail, error) {
	j, err := p.jail().with(flags, owner)
	if err == nil && flags&cloneNewNet != 0 { // W39-S06: a stack of its own, lo alone
		if j.net, err = p.sys.newNetNS(); err == nil {
			j.net.owner = owner // W41-S08
		}
	}
	if err == nil && flags&cloneNewCgroup != 0 { // W39-S04: rooted at the caller's group
		j.cg = &cgNS{id: lastNS.Add(1), root: p.cgroupOf(), owner: owner}
	}
	if err != nil || flags&cloneNewPID == 0 {
		return j, err
	}
	if p.pidSpace().level >= maxPidLevel {
		return nil, syscall.ENOSPC
	}
	j.pid = newPidNS(p.pidSpace())
	j.pid.owner = owner // W41-S08
	return j, nil
}

// outID is a call's answer that is a pid or tid when positive (fork, clone),
// as p names it; an error stays as it is.
func (p *Process) outID(r int64) int64 {
	if r <= 0 {
		return r
	}
	return int64(p.out(int(r)))
}

// initIgnores says whether p, its pid namespace's init, drops sig from
// from: one sent from inside its namespace that it has no handler for
// (SIGKILL and SIGSTOP included), as Linux's SIGNAL_UNKILLABLE.
func (p *Process) initIgnores(from *Process, sig int) bool {
	if from == nil || !p.isNSInit() || from.pidSpace() != p.pidSpace() {
		return false
	}
	p.mu.Lock()
	act := p.actions[sig]
	p.mu.Unlock()
	return sig == sigKILL || sig == sigSTOP || act.handler == sigDFL
}

// reaperFor is who adopts p's orphans: the nearest subreaper above it
// (W41-S05, subreaper.go), else its namespace's init while that lives and
// is not p, else the kernel's init (s.mu held).
func (p *Process) reaperFor() *Process {
	ns := p.pidSpace()
	ns.mu.Lock()
	r := ns.init
	ns.mu.Unlock()
	if sr := p.subreaperFor(r); sr != nil {
		return sr
	}
	if ns.level == 0 || r == nil || r == p || r.zombie || ns.dying {
		return p.sys.init
	}
	return r
}

// endNamespace kills every other process of p's namespace, and of those
// below it, once p, its init, has ended; nothing joins it after.
func (p *Process) endNamespace() {
	if !p.isNSInit() {
		return
	}
	ns := p.pidSpace()
	ns.mu.Lock()
	ns.dying = true
	ns.mu.Unlock()
	s := p.sys
	s.mu.Lock()
	var rest []*Process
	for _, q := range s.byPID {
		if q != p && !q.zombie && q.pidSpace().under(ns) {
			rest = append(rest, q)
		}
	}
	s.mu.Unlock()
	for _, q := range rest {
		q.send(sigKILL, sigInfo{signo: sigKILL, code: siKernel})
	}
}

// outPid rewrites a struct ucred's pid (its first word) as p names it,
// and since W41-S08 its uid and gid as p's user namespace names them.
func (p *Process) outPid(b []byte) []byte {
	le := binary.LittleEndian
	pid := int(int32(le.Uint32(b)))
	le.PutUint32(b, uint32(p.out(pid)))
	if c := p.Cred(); c.User != nil && len(b) >= ucredBytes {
		le.PutUint32(b[4:], c.User.fromKernel(le.Uint32(b[4:]), false))
		le.PutUint32(b[8:], c.User.fromKernel(le.Uint32(b[8:]), true))
	}
	return b
}
