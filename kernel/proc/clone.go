package proc

// clone.go - clone(2) (W12-S01): the fork shape (a new process) and the
// thread shape (a new thread in this process, as pthread_create and the Go
// runtime ask). A new thread is registered before it can run, so its first
// system call always finds it. A fork with CLONE_PIDFD (BUG-0116: Qt's
// forkfd, once waitid takes P_PIDFD) gives the parent a pidfd for the
// child at parent_tid. Docs: docs/04-plan/waves/WAVE-12-ports.md.

import (
	"encoding/binary"
	"syscall"
)

const (
	cloneVM            = 0x100
	cloneFS            = 0x200
	cloneFiles         = 0x400
	cloneSighand       = 0x800
	clonePidfd         = 0x1000
	cloneVfork         = 0x4000
	cloneThread        = 0x10000
	cloneSettls        = 0x80000
	cloneParentSettid  = 0x100000
	cloneChildCleartid = 0x200000
	cloneChildSettid   = 0x1000000
	exitSignal         = 0xFF // low byte: the signal sent to the parent at exit

	threadNeeds = cloneVM | cloneSighand | cloneThread
)

// clone(flags, stack, parent_tid, child_tid, tls) on x86-64.
func sysCloneFn(t *Thread, a [6]uint64) (int64, bool) {
	return ok(t.clone(a[0], a[1], a[2], a[3], a[4], a[2], sysClone))
}

// clone is clone(2) and clone3(2) (W39-S03, clone3.go): the fork shape's
// pidfd goes to pidfdVA (clone's parent_tid, clone3's own field); nr is
// the call, for a tracer's events.
func (t *Thread) clone(flags, stack, parentTID, childTID, tls, pidfdVA uint64, nr uint64) int64 {
	switch {
	case flags&clonePidfd != 0 && flags&(cloneThread|cloneParentSettid) != 0:
		return -int64(syscall.EINVAL) // a pidfd is a process's; parent_tid holds one of them
	case flags&cloneThread != 0 && flags&cloneNewAll != 0:
		return -int64(syscall.EINVAL) // a thread shares its process's namespaces
	case flags&cloneThread == 0: // a new process: fork (CLONE_VM|CLONE_VFORK copies too)
		var j *Jail
		if flags&cloneNewAll != 0 { // W39-S02: the child's own namespaces
			c := t.p.Cred()
			if flags&cloneNewUser != 0 { // W41-S08: the child's, owning its other new parts
				if flags&cloneFS != 0 {
					return -int64(syscall.EINVAL)
				}
				ns, err := newUserNS(&c, t.p.root() != "/")
				if err != nil {
					return errno(err)
				}
				c.enterUserNS(ns)
			}
			if e := mayNamespace(&c, flags); e != 0 {
				return e
			}
			var err error
			if j, err = t.p.newJail(flags, c.User); err != nil {
				return errno(err)
			}
			j.user = c.User
			if flags&cloneNewUser == 0 {
				j.user = nil
			}
		}
		if flags&cloneNewNet == 0 && t.net.Load() != nil { // W41-S07: in the forking thread's network namespace
			if j == nil {
				j = t.p.jail()
			}
			j = t.threadJail(j)
		}
		pid := t.forkShared(stack, cloneEvent(flags), nr, j, flags&(cloneVM|cloneFiles|cloneVfork), cloneIDs{flags, parentTID, childTID, tls}) // on the stack it was given (BUG-0028)
		if pid > 0 && flags&clonePidfd != 0 {
			return t.p.outID(t.p.forkPidfd(int(pid), pidfdVA))
		}
		return t.p.outID(pid) // W39-S03: as the parent names it
	case flags&threadNeeds != threadNeeds || flags&(cloneFS|cloneFiles) != cloneFS|cloneFiles:
		return -int64(syscall.EINVAL) // a thread shares memory, handlers, files and cwd
	}
	f := t.followFor(cloneEvent(flags)) // W35-S03: PTRACE_O_TRACECLONE
	tid := t.cloneThread(flags, stack, parentTID, childTID, tls, f)
	if tid > 0 && f != nil {
		t.forkEvent(f, int(tid), nr)
	}
	return t.p.outID(tid)
}

// cloneThread starts a thread of t's process from t's registers: RAX 0, the
// given stack (0: the same), TLS if CLONE_SETTLS. It returns the new TID.
func (t *Thread) cloneThread(flags, stack, parentTID, childTID, tls uint64, f *follow) int64 {
	p, s := t.p, t.p.sys
	var regs Regs
	if err := s.nu.Regs(t.nt, &regs, false); err != nil {
		return errno(err)
	}
	regs.RAX = 0
	if stack != 0 {
		regs.RSP = stack
	}
	p.mu.Lock()
	fs, mask, cpus := t.fs, t.sigMask, t.affinity
	p.mu.Unlock()
	if flags&cloneSettls != 0 {
		fs = tls
	}
	regs.FSBase = fs
	t.clearForcedTF(&regs)
	if f != nil {
		regs.Flags = RegsStartHeld
	}
	g := p.cgroupOf()
	if !g.Tree().CanChargePids(g, 1) { // W39-S04: pids.max
		return -int64(syscall.EAGAIN)
	}
	tid := s.newID()
	if !p.pidSpace().add(tid) { // W39-S03: a number in its pid namespace too
		return -int64(syscall.ENOMEM)
	}
	g.Tree().ForcePids(g, 1)
	var word [4]byte
	binary.LittleEndian.PutUint32(word[:], uint32(p.out(tid)))
	for _, w := range []struct {
		flag, va uint64
	}{{cloneParentSettid, parentTID}, {cloneChildSettid, childTID}} {
		if flags&w.flag != 0 {
			p.mem.CopyOut(w.va, word[:]) // a bad address is ignored, as Linux does
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := t.startBeside(tid, &regs)
	if err != nil {
		p.pidSpace().drop(tid)
		g.Tree().UnchargePids(g, 1)
		return errno(err)
	}
	c.inheritSec(t)                   // W38-S02: its creator's seccomp chain
	c.slackNs.Store(t.slackNs.Load()) // W45-S03: and its timer slack
	p.placeThread(c.nt)               // W39-S05: its process's cpu group
	p.mu.Lock()
	c.name = t.name                              // BUG-0318: a thread is called what its creator is
	c.sigMask, c.fs, c.affinity = mask, fs, cpus // the alternate signal stack is not inherited (Linux)
	if flags&cloneChildCleartid != 0 {
		c.clearTID = childTID
	}
	p.mu.Unlock()
	if f != nil {
		f.attachLocked(c)
	}
	return int64(tid)
}

// fork: a copy of p (memory, descriptors, and the calling thread's
// registers with RAX = 0) as its child, with one thread; event is the
// ptrace event it is to a tracer (W35-S03, ptraceevent.go).
func (t *Thread) fork(event int, nr uint64) int64 {
	return t.forkShared(0, event, nr, nil, 0, cloneIDs{})
}

// forkOnto is fork whose child starts on stack (0: the caller's). clone's
// process shape passes one: musl's posix_spawn (and so system()) clones with
// CLONE_VM|CLONE_VFORK onto a stack holding the function the child runs,
// and a child on the parent's stack jumped to garbage (BUG-0028).
// share is clone's CLONE_VM, CLONE_FILES and CLONE_VFORK (W41-S09,
// sharevm.go): the child runs in its parent's memory, with its descriptor
// table, and the parent waits until the child execs or exits.
func (t *Thread) forkShared(stack uint64, event int, nr uint64, j *Jail, share uint64, ids cloneIDs) int64 {
	f := t.followFor(event)
	pid, c := t.forkFollowed(stack, f, j, share, ids)
	if pid > 0 && f != nil {
		t.forkEvent(f, int(pid), nr)
	}
	if pid > 0 && share&cloneVfork != 0 {
		c.waitVfork()
	}
	if pid > 0 && f != nil {
		t.vforkDoneEvent(f, int(pid), nr) // BUG-0162: once the child has let go
	}
	return pid
}

// forkFollowed is forkOnto's child, traced as f says (nil: not traced).
// j is the child's jail (nil: the parent's, W39-S02).
func (t *Thread) forkFollowed(stack uint64, f *follow, j *Jail, share uint64, ids cloneIDs) (int64, *Process) {
	p, s := t.p, t.p.sys
	var regs Regs
	if err := s.nu.Regs(t.nt, &regs, false); err != nil {
		return errno(err), nil
	}
	mem, fds, err := p.forkShares(share)
	if err != nil {
		return errno(err), nil
	}
	closer, owner := fds.onClose, fds.owner
	c := s.newProcess(p.Path, mem, fds)
	if share&cloneFiles != 0 {
		fds.onClose, fds.owner = closer, owner // the table's locks stay its first owner's (BUG-0251)
	}
	if share&cloneVfork != 0 {
		c.vforkDone = make(chan struct{})
	}
	p.mu.Lock()
	c.brkStart, c.brk, c.mmapNext, c.cwd, c.umask = p.brkStart, p.brk, p.mmapNext, p.cwd, p.umask
	c.persona = p.persona             // W35-S05
	c.rootDir.Store(p.rootDir.Load()) // W39-S01
	if j == nil {
		j = p.jailPtr.Load()
	}
	kids := p.pidSpace() // W39-S03: the child's pid namespace is the parent's pid_for_children
	if j != nil && j.pid != nil {
		kids = j.pid
		cj := *j
		cj.pid = nil // the child's own children are made in its namespace
		j = &cj
	}
	if kids.level > 0 {
		c.pidns = kids
	}
	c.cg.Store(p.cg.Load()) // W39-S04: the parent's cgroup
	var newUser *userNS     // W41-S08: a new user namespace is the child's cred's
	if j != nil && j.user != nil {
		newUser = j.user
		cj := *j
		cj.user = nil
		j = &cj
	}
	c.jailPtr.Store(j) // W39-S02
	c.nice = p.nice
	for r, l := range p.rlims {
		if c.rlims == nil {
			c.rlims = map[uint64][2]uint64{}
		}
		c.rlims[r] = l
	}
	c.ctty, c.noCtty, c.lostTTY = p.ctty, p.noCtty, p.lostTTY
	c.argv, c.envp = p.argv, p.envp // never changed in place: execve replaces them
	c.cred = p.cred.clone()
	if newUser != nil {
		c.cred.enterUserNS(newUser)
	}
	c.auid, c.ses = p.auid, p.ses           // W37-S02: a login session's children stay in it
	c.actions = p.actions                   // pending signals are not inherited
	c.undumpable = p.undumpable             // the mm's flag, as Linux copies it (W35-S02)
	c.coreFilter.Store(p.coreFilter.Load()) // W44-S05: coredump_filter, as Linux copies it
	p.inheritPledgeLocked(c)                // W38-S04
	mask, fs, altSP, altSize, cpus, name := t.sigMask, t.fs, t.altSP, t.altSize, t.affinity, t.name
	p.mu.Unlock()
	c.PPID, c.PGID, c.SID = p.PID, p.PGID, p.SID
	regs.RAX = 0
	if stack != 0 {
		regs.RSP = stack
	}
	if ids.flags&cloneSettls != 0 { // BUG-0303
		fs, regs.FSBase = ids.tls, ids.tls
	}
	t.clearForcedTF(&regs) // a parent's single step is not its child's
	if f != nil {
		regs.Flags = RegsStartHeld // stopped for the tracer before it runs
	}
	if g := p.cgroupOf(); !g.Tree().CanChargePids(g, 1) { // W39-S04: pids.max
		mem.Close()
		c.fds.release()
		return -int64(syscall.EAGAIN), nil
	}
	if !kids.add(c.PID) { // its init has ended: Linux answers ENOMEM
		mem.Close()
		c.fds.release()
		return -int64(syscall.ENOMEM), nil
	}
	kids.claimInit(c)
	ids.tellFork(p, c, mem)
	s.mu.Lock()
	defer s.mu.Unlock()
	tid, err := uint64(0), error(syscall.EINTR)
	if !t.ending() { // BUG-0343: a process that has ended adopts nobody
		tid, err = s.nu.StartThreadFrom(mem.Space(), &regs)
	}
	if err != nil {
		kids.drop(c.PID)
		mem.Close()
		c.fds.release()
		return errno(err), nil
	}
	ct := s.register(c, tid)
	ct.inheritSec(t) // W38-S02: the forking thread's seccomp chain
	ct.sigMask, ct.fs, ct.altSP, ct.altSize, ct.affinity, ct.name = mask, fs, altSP, altSize, cpus, name
	if ids.flags&cloneChildCleartid != 0 {
		ct.clearTID = ids.childTID
	}
	p.children[c.PID] = c
	if f != nil {
		f.attachLocked(ct)
	}
	return int64(c.PID), c
}
