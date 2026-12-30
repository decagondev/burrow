package proc

// pledge.go - OpenBSD's pledge(2) and unveil(2) as Burrow's calls 0x4010
// and 0x4011 (W38-S04, include/burrow/pledge.h). pledge compiles its
// promises with kernel/pledge into a seccomp program kept on the process,
// apart from the threads' own chains (seccomp.go), so execve can replace
// it with the execpromises; it is checked first in Thread.syscall and in
// the dispatcher's quick path, and a refusal kills with SIGABRT (ENOSYS
// under "error") and is an audit `pledge` record naming the promise.
// unveil builds a Landlock ruleset of its own (r, w, x, c) and makes it the
// process's `Cred.Unveil` domain, which landlockcheck.go asks beside its
// Landlock domain; unveil(NULL, NULL), or pledging without "unveil",
// locks it; execve drops it. Promises and execpromises only shrink.
// Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S04).

import (
	"fmt"
	"syscall"

	"burrow/kernel/audit"
	"burrow/kernel/landlock"
	"burrow/kernel/pledge"
	"burrow/kernel/seccomp"
)

// pledgeState is a set of promises and its program, immutable once made,
// so the dispatcher reads a process's with one load (Process.pledge).
type pledgeState struct {
	set    pledge.Set
	filter *seccomp.Filter
}

const promiseMax = 1024

// newPledge compiles s.
func newPledge(s pledge.Set) *pledgeState {
	f, err := seccomp.Push(nil, pledge.Compile(s), false)
	if err != nil {
		panic(fmt.Sprintf("pledge: %v", err)) // a compiled set is never too long (pledge_test.go)
	}
	return &pledgeState{set: s, filter: f}
}

// readPromises is the promise string at va (none for 0).
func (p *Process) readPromises(va uint64) (pledge.Set, bool, int64) {
	if va == 0 {
		return 0, false, 0
	}
	str, err := p.mem.CString(va, promiseMax)
	if err != nil {
		return 0, false, errno(err)
	}
	s, perr := pledge.Parse(str)
	if perr != nil {
		return 0, false, -int64(syscall.EINVAL)
	}
	return s, true, 0
}

// pledge(promises, execpromises): either may be NULL, leaving it as it is.
func sysPledgeFn(p *Process, a [6]uint64) (int64, bool) {
	set, setOn, e := p.readPromises(a[0])
	if e != 0 {
		return ok(e)
	}
	exec, execOn, e := p.readPromises(a[1])
	if e != 0 {
		return ok(e)
	}
	defer p.main.filterChanged() // W55-S03, after the lock (quickfutex.go)
	p.mu.Lock()
	defer p.mu.Unlock()
	if cur := p.pledge.Load(); setOn && cur != nil && set&^cur.set != 0 {
		return ok(-int64(syscall.EPERM)) // promises only shrink
	}
	if execOn && p.execPledge != nil && exec&^p.execPledge.set != 0 {
		return ok(-int64(syscall.EPERM))
	}
	if setOn {
		p.pledge.Store(newPledge(set))
		if set&pledge.Unveil == 0 {
			p.unveilLocked = true // OpenBSD: pledging without "unveil" ends unveil
		}
	}
	if execOn {
		p.execPledge = newPledge(exec)
	}
	return ok(0)
}

// pledgeCheck applies p's promises to call nr: run reports the call may
// go on; otherwise res is its answer, or exited the process is gone.
func (t *Thread) pledgeCheck(pl *pledgeState, nr uint64, a [6]uint64) secVerdict {
	d := seccomp.Data{NR: int32(nr), Arch: seccomp.ArchX86_64, Args: a}
	if pl.filter.Allowed(&d) {
		return secVerdict{run: true, nr: nr, args: a}
	}
	ret, _ := pl.filter.Decide(&d)
	switch seccomp.Action(ret) {
	case seccomp.RetAllow:
		return secVerdict{run: true, nr: nr, args: a}
	case seccomp.RetErrno:
		t.pledgeRecord(pl, nr, a, false)
		return secVerdict{res: -int64(ret & seccomp.RetData)}
	}
	t.pledgeRecord(pl, nr, a, true)
	t.p.exit(0, sigABRT, fmt.Sprintf("pledge: call %d wants %q", nr, pledge.Lacks(pl.set, int(nr), a)))
	return secVerdict{exited: true}
}

func (t *Thread) pledgeRecord(pl *pledgeState, nr uint64, a [6]uint64, killed bool) {
	l := t.p.sys.audit
	if l == nil || l.Enabled() == 0 {
		return
	}
	f := audit.Fields{"syscall": nr, "promises": pl.set.String(), "needs": pledge.Lacks(pl.set, int(nr), a)}
	if killed {
		f["sig"] = sigABRT
	}
	l.Emit(audit.TypePledge, t.p.subject(), f)
}

// pledgeQuick says whether the dispatcher may answer call nr itself: p's
// promises allow it outright.
func (p *Process) pledgeQuick(nr uint64, a [6]uint64) bool {
	pl := p.pledge.Load()
	if pl == nil {
		return true
	}
	d := seccomp.Data{NR: int32(nr), Arch: seccomp.ArchX86_64, Args: a}
	if pl.filter.Allowed(&d) {
		return true
	}
	ret, _ := pl.filter.Decide(&d)
	return seccomp.Action(ret) == seccomp.RetAllow
}

// pledgedExec says whether execve gives p's programs promises. Such a
// program gains nothing from its set-id bits: root's program cut short by
// promises it does not expect is a way to misuse it (BUG-0325).
func (p *Process) pledgedExec() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.execPledge != nil
}

// execPledgeLocked is execve's change (p.mu held): the execpromises, if
// any, become the promises (and stay the execpromises), else the program
// runs unpledged; unveil's view is dropped (c is the new program's Cred).
func (p *Process) execPledgeLocked(c *Cred) {
	p.pledge.Store(p.execPledge)
	c.Unveil, p.unveil, p.unveilLocked = nil, nil, false
}

// inheritPledgeLocked gives child (made by fork, not yet running) p's
// promises, execpromises and unveil ruleset.
func (p *Process) inheritPledgeLocked(child *Process) {
	child.pledge.Store(p.pledge.Load())
	child.execPledge, child.unveil, child.unveilLocked = p.execPledge, p.unveil.Clone(), p.unveilLocked
}

// unveil's permission letters as Landlock rights.
const (
	unveilR = landlock.ReadFile | landlock.ReadDir
	unveilW = landlock.WriteFile | landlock.Truncate
	unveilX = landlock.Execute
	unveilC = landlock.MakeReg | landlock.MakeDir | landlock.MakeSym | landlock.MakeSock | landlock.MakeFifo |
		landlock.MakeChar | landlock.MakeBlock | landlock.RemoveFile | landlock.RemoveDir | landlock.Refer
	unveilAll = unveilR | unveilW | unveilX | unveilC
)

// unveil(path, permissions).
func sysUnveilFn(p *Process, a [6]uint64) (int64, bool) {
	if a[0] == 0 && a[1] == 0 { // lock
		p.mu.Lock()
		p.unveilLocked = true
		p.mu.Unlock()
		return ok(0)
	}
	if a[0] == 0 || a[1] == 0 {
		return ok(-int64(syscall.EINVAL))
	}
	perms, err := p.mem.CString(a[1], 8)
	if err != nil {
		return ok(errno(err))
	}
	var rights uint64
	for _, ch := range perms {
		switch ch {
		case 'r':
			rights |= unveilR
		case 'w':
			rights |= unveilW
		case 'x':
			rights |= unveilX
		case 'c':
			rights |= unveilC
		default:
			return ok(-int64(syscall.EINVAL))
		}
	}
	name, err := p.atFollow(atFDCWDArg, a[0], true)
	if err != nil {
		return ok(errno(err))
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.unveilLocked {
		return ok(-int64(syscall.EPERM))
	}
	if p.unveil == nil {
		p.unveil, _ = landlock.NewRuleset(unveilAll, 0, 0)
		p.unveil.Nearest = true
	}
	p.unveil.Show(name, rights)                        // "" hides name, below a directory that shows too (BUG-0325)
	d, _ := (*landlock.Domain)(nil).Restrict(p.unveil) // a fresh snapshot, one layer
	n := p.cred.clone()
	n.Unveil = d
	p.cred = n
	return ok(0)
}

func init() {
	table[pledge.SysPledge] = sysPledgeFn
	table[pledge.SysUnveil] = sysUnveilFn
}
