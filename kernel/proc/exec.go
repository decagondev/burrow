package proc

// exec.go - execve(2) (W10-S02; threads since W12-S01): a new program in
// place of the calling one, same pid, descriptors kept unless close-on-exec.
// Everything that can fail happens before the old image goes; then the
// other threads end and the caller becomes the main thread. A set-user-id
// or set-group-id program takes its owner's ids as the effective (and
// saved) ones (W19-S03). Never leaves a process half replaced.
// Docs: POSIX_COVERAGE.md.

import (
	"errors"
	"io/fs"
	"path"
	"syscall"

	"burrow/kernel/landlock"
	"burrow/kernel/vfs"
)

// execve: a new program in place of this one (same pid, descriptors stay
// open). Everything that can fail happens before the old image goes; then
// every other thread ends and the caller becomes the main thread.
func (t *Thread) execve(pathVA, argvVA, envpVA uint64) int64 {
	name, err := t.p.mem.CString(pathVA, 4096)
	if err != nil {
		return errno(err)
	}
	return t.execName(name, true, argvVA, envpVA)
}

// execName is execve of name (a user path), following a final link when
// follow is set (execveat's AT_SYMLINK_NOFOLLOW clears it).
func (t *Thread) execName(name string, follow bool, argvVA, envpVA uint64) int64 {
	p, s := t.p, t.p.sys
	budget := maxExecSize
	argv, err := p.strings(argvVA, &budget)
	if err != nil {
		return errno(err)
	}
	envp, err := p.strings(envpVA, &budget)
	if err != nil {
		return errno(err)
	}
	file, err := p.resolvePath(name, follow)
	if err != nil {
		return errno(err)
	}
	if info, err := p.statPath(file, false); err == nil && isLink(info) {
		return -int64(syscall.ELOOP) // AT_SYMLINK_NOFOLLOW on a link
	}
	cred := p.Cred()
	if err := p.permit(&cred, file, mayExec); err != nil { // W19-S04
		return errno(err)
	}
	if !p.llAllow(&cred, file, landlock.Execute) { // W38-S03
		return -int64(syscall.EACCES)
	}
	if p.mountFlags(file)&vfs.NoExec != 0 { // W39-S01
		return -int64(syscall.EACCES)
	}
	prog, head, info, err := s.openProgram(p.files(), file)
	if err != nil {
		return errno(err)
	}
	run, argv, err := p.script(name, file, head, argv) // "#!" (W16-S04)
	if err != nil {
		return errno(err)
	}
	if run != file { // the interpreter runs instead
		if err := p.permit(&cred, run, mayExec); err != nil {
			return errno(err)
		}
		if !p.llAllow(&cred, run, landlock.Execute) || p.mountFlags(run)&vfs.NoExec != 0 {
			return -int64(syscall.EACCES)
		}
		if prog, _, info, err = s.openProgram(p.files(), run); err != nil {
			return errno(err)
		}
		file = run
	}
	// From the choice of the ids to the new program in place no tracer may
	// attach, as under Linux's cred_guard_mutex (BUG-0255; attach waits).
	p.execMu.Lock()
	if t.gone() { // another thread's execve went first
		p.execMu.Unlock()
		return -int64(syscall.EAGAIN)
	}
	id := execCred(&cred, info, p.mountFlags(file)&vfs.NoSuid != 0 || p.pledgedExec(), t.tracedUnsafe(cred.User))
	im, err := s.prepare("/"+file, prog, argv, envp, id, p.persona&personaNoRandomize != 0 && !id.Secure, p.root(), p.files())
	if err != nil {
		p.execMu.Unlock()
		s.log.Warnf("pid %d (%s): execve /%s: %v", p.PID, path.Base(p.Path), file, err)
		return execErrno(err)
	}
	t.endOthers()
	t.netToProcess() // W41-S07 (threadnet.go)
	if err := s.nu.SetSpace(t.nt, im.mem.Space()); err != nil {
		p.execMu.Unlock()
		im.mem.Close()
		return errno(err)
	}
	fresh := FreshRegs(im.entry, im.sp)
	if err := s.nu.Regs(t.nt, &fresh, true); err != nil {
		s.log.Errorf("pid %d: execve registers: %v", p.PID, err)
	}
	t.exitRobust(p.mem, p.out(t.TID)) // W41-S10: as Linux's exec_mm_release, then the list is gone
	t.clearChildTID()                 // BUG-0318: who shares the memory still waits for it
	if !p.mem.Shared() {              // W41-S09: a vfork child leaves its parent's futexes
		s.futexDrop(p.mem)
	}
	old := p.mem
	p.mu.Lock()
	delete(p.threads, t.TID)
	if t.TID != p.PID {
		p.pidSpace().drop(t.TID) // W39-S03: the leader's number is the thread's now
		p.cgroupOf().Tree().UnchargePids(p.cgroupOf(), 1)
	}
	oldTID := t.TID
	t.TID, t.fs, t.altSP, t.altSize, t.clearTID, t.name = p.PID, 0, 0, 0, 0, ""
	t.robustList = 0
	if name != "" { // W41-S05: the name it was run by, as Linux's comm (a link's own: alpine's sleep, not busybox)
		t.name = comm(name)
	}
	t.clearDebug() // W35-S06: a new program starts with no breakpoints
	p.threads[t.TID], p.main = t, t
	p.execPledgeLocked(&cred) // W38-S04: execpromises; unveil dropped
	p.deleteTimersLocked()    // W46-S03: as Linux's exit_itimers at exec
	p.mem, p.Path, p.cred = im.mem, "/"+file, cred
	im.mem.setCgroup(p.cg.Load()) // W39-S04: the new image's frames are the group's too
	soft, _ := p.limits(rlimitAS)
	im.mem.setASLimit(soft)          // W46-S04: RLIMIT_AS from here on (aslimit.go)
	p.undumpable = cred.execSecure() // W35-S02: a set-id program may not be traced
	if id.Secure {
		p.pdeathSig = 0                   // W38-S06, as Linux's set-id execve
		p.persona &^= personaClearOnSetID // W35-S05, as Linux's bprm->per_clear
	}
	if len(argv) == 0 {
		argv = []string{"/" + file}
	}
	p.argv, p.envp = argv, envp
	p.brkStart, p.brk, p.mmapNext = im.end, im.end, im.mem.Layout.MmapBase
	p.wxNeeded, p.wxSeen = im.wxNeeded, false // W38-S05
	for sig := range p.actions {              // handlers do not survive the old program; "ignore" does
		if p.actions[sig].handler != sigIGN {
			p.actions[sig] = sigaction{}
		}
	}
	p.mu.Unlock()
	p.execMu.Unlock()
	p.unshareFiles() // W41-S09: a shared table is the old program's, as Linux's unshare_files
	p.fds.closeOnExec()
	if err := old.Close(); err != nil {
		s.log.Errorf("pid %d: execve: free memory: %v", p.PID, err)
	}
	p.endVfork()        // W41-S09: the parent runs again once the child has its own memory
	t.execEvent(oldTID) // W35-S02: SIGTRAP; S03: or PTRACE_EVENT_EXEC (ptraceevent.go)
	return 0            // RAX of the new program's first instruction
}

// gone says whether t's process has ended or dropped it.
func (t *Thread) gone() bool {
	t.p.mu.Lock()
	defer t.p.mu.Unlock()
	return t.exited
}

// execCred is c after execve of the opened file info describes (never its
// path again: BUG-0254): the set-user-id bit gives the
// effective uid the file's owner (root when the file system keeps no
// owners), the set-group-id bit (with group execute; without it marks
// locking, as Linux reads it) the effective gid; the saved and fs ids follow
// the effective ones, and the capabilities follow capability.go's execCaps
// (no_new_privs and a nosuid mount ignore the set-id bits). A script's own
// bits do not count: info is what runs. unsafe: t is traced by one who may
// not trace the new program, which then gains nothing (BUG-0255).
func execCred(c *Cred, info fs.FileInfo, nosuid, unsafe bool) AuxIDs {
	old := c.clone()
	if !c.NoNewPrivs && !nosuid { // W38-S01, W39-S01
		a, _ := vfs.AttrOf(info)
		m := info.Mode()
		if ns := c.userNS(); !ns.mapped(a.UID, false) || !ns.mapped(a.GID, true) {
			m &^= fs.ModeSetuid | fs.ModeSetgid // W41-S08: an owner with no name in the caller's user namespace gives nothing (bprm_fill_uid)
		}
		if m&fs.ModeSetuid != 0 {
			c.UID[idEff] = a.UID
		}
		if m&fs.ModeSetgid != 0 && m&0o010 != 0 {
			c.GID[idEff] = a.GID
		}
	}
	denied := c.execCaps(&old, unsafe)
	c.UID[idSaved], c.UID[idFS] = c.UID[idEff], c.UID[idEff]
	c.GID[idSaved], c.GID[idFS] = c.GID[idEff], c.GID[idEff]
	return AuxIDs{UID: c.UID[idReal], EUID: c.UID[idEff], GID: c.GID[idReal], EGID: c.GID[idEff],
		Secure: denied || c.execSecure()}
}

// endOthers ends every thread of t's process but t (execve).
func (t *Thread) endOthers() {
	p, s := t.p, t.p.sys
	p.mu.Lock()
	var others []*Thread
	for tid, o := range p.threads {
		if o != t {
			o.exited = true
			o.wakeLocked() // its blocked handler returns, and answers nobody (BUG-0026)
			others = append(others, o)
			delete(p.threads, tid)
			if tid != p.PID {
				p.pidSpace().drop(tid) // W39-S03
				p.cgroupOf().Tree().UnchargePids(p.cgroupOf(), 1)
			}
		}
	}
	p.mu.Unlock()
	p.endThreads(others)   // their CPU time stays the process's (W23-S02)
	dropThreadNets(others) // W41-S07 (threadnet.go)
	s.mu.Lock()
	for _, o := range others {
		delete(s.byTID, o.nt)
		s.gone[o.nt] = true
	}
	s.mu.Unlock()
	for _, o := range others {
		s.nu.Kill(o.nt)
	}
	p.leaving.Wait() // BUG-0282: threads that were ending by themselves
}

// strings reads a NULL-terminated array of string pointers (argv, envp),
// taking each string and its pointer from *budget (E2BIG when it runs out).
func (p *Process) strings(va uint64, budget *int) ([]string, error) {
	var out []string
	for i := 0; va != 0; i++ {
		if *budget < 8 {
			return nil, syscall.E2BIG
		}
		*budget -= 8
		var b [8]byte
		if err := p.mem.CopyIn(va+uint64(8*i), b[:]); err != nil {
			return nil, err
		}
		ptr := uint64(b[0]) | uint64(b[1])<<8 | uint64(b[2])<<16 | uint64(b[3])<<24 |
			uint64(b[4])<<32 | uint64(b[5])<<40 | uint64(b[6])<<48 | uint64(b[7])<<56
		if ptr == 0 {
			return out, nil
		}
		str, err := p.mem.CString(ptr, min(*budget, maxExecString))
		if errors.Is(err, syscall.ENAMETOOLONG) {
			return nil, syscall.E2BIG
		} else if err != nil {
			return nil, err // a string that is not there is EFAULT (BUG-0318)
		}
		*budget -= len(str) + 1
		out = append(out, str)
	}
	return nil, nil
}

// execErrno is execve's answer when loading the new image failed: the
// errno underneath (ENOMEM when memory or a nucleus table ran out, EIO for
// a read the disk refused) or, for a program that is not one Burrow runs,
// ENOEXEC (BUG-0042: every failure had been ENOEXEC, so CPython's test
// runner reported "Exec format error" for its own python3 under load).
func execErrno(err error) int64 {
	var e syscall.Errno
	if errors.As(err, &e) {
		return -int64(e)
	}
	return -int64(syscall.ENOEXEC)
}
