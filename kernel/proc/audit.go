package proc

// audit.go - system calls recorded for kernel/audit (W37-S02). Every call
// of every path (handle, quick, a traced call) goes through
// Thread.syscall, so the one test here is Filter.MayWant: with no rule an
// atomic load; the rules decide after the call (S03). A recorded call becomes one record: the subject (ids, the
// login uid and session, comm, exe, tty), the call's number, first four
// arguments and result, and what auditargs.go reads from its arguments
// before the call (paths, a socket address, execve's argv) and after it
// (an accepted peer); credentials before and after when the call changed
// them; "denied" for EACCES and EPERM. A deny rule (S06) refuses a call
// with EACCES before it runs and records it with "action": "deny";
// nothing else here changes what a call does.
// Docs: docs/04-plan/waves/WAVE-37-audit.md.

import (
	"fmt"
	"io/fs"
	"syscall"

	"burrow/kernel/audit"
	"burrow/kernel/tty"
	"burrow/kernel/vfs"
)

// SetAudit gives the system its log (nil: no audit, every call
// unrecorded); a rule's path is resolved in the system's tree.
func (s *System) SetAudit(l *audit.Log) {
	s.audit = l
	if l != nil {
		l.Resolve = s.auditTarget
		l.Changed = s.auditChanged // W55-S03
	}
}

// auditTarget is a rule's path as the tree knows it, links followed, and
// whether it is a directory; a path not there yet stays as given.
func (s *System) auditTarget(name string) (string, bool) {
	r, ok := s.files.(resolver)
	if !ok {
		return name, false
	}
	res, err := r.ResolveAs(name, true, vfs.Caller{}, nil)
	if err != nil {
		return name, false
	}
	info, err := fs.Stat(s.files, res)
	return fromRoot(res), err == nil && info.IsDir()
}

// Audit is the system's log, or nil.
func (s *System) Audit() *audit.Log { return s.audit }

// audited runs a call the filter may want; the rules decide once it is
// done, and only a call they want becomes a record.
func (t *Thread) audited(nr uint64, a [6]uint64) (int64, bool) {
	p := t.p
	l := p.sys.audit
	l.Wait() // audit=block while the store cannot write (W37-S04)
	f := audit.Fields{"syscall": nr, "args": []string{hex(a[0]), hex(a[1]), hex(a[2]), hex(a[3])}}
	p.auditBefore(nr, a, f)
	c := &audit.Call{NR: nr, Args: [4]uint64{a[0], a[1], a[2], a[3]}, Perm: p.auditPerm(nr, a)}
	if l.NeedsPaths(nr) {
		c.Paths = p.auditResolve(nr, a)
	}
	c.Subj = t.subject()
	if deny, keys := l.Denied(c); deny { // W37-S06: refused before it runs, always recorded
		res := -int64(syscall.EACCES)
		f["result"], f["success"], f["denied"], f["action"] = res, false, true, "deny"
		if len(keys) > 0 {
			f["key"] = keys
		}
		l.Emit(audit.TypeSyscall, c.Subj, f)
		return res, false
	}
	before := subjIDs(c.Subj)
	res, exited := t.run(nr, a)
	c.Result, c.Exited = res, exited
	if !exited {
		c.Subj = t.subject() // after: an execve's new exe and comm, a set*id's ids
	}
	want, keys := l.Decide(c)
	if !want {
		return res, exited
	}
	f["result"], f["success"] = res, res >= 0
	if res == -int64(syscall.EACCES) || res == -int64(syscall.EPERM) {
		f["denied"] = true
	}
	if len(keys) > 0 {
		f["key"] = keys
	}
	if !exited {
		p.auditAfter(nr, a, res, f)
		if ai := subjIDs(c.Subj); ai != before {
			f["cred_before"], f["cred_after"] = before, ai
		}
	}
	l.Emit(audit.TypeSyscall, c.Subj, f)
	return res, exited
}

func hex(v uint64) string { return fmt.Sprintf("%#x", v) }

// subject is who t is now.
func (t *Thread) subject() *audit.Subject {
	p := t.p
	p.mu.Lock()
	name := t.nameLocked()
	p.mu.Unlock()
	return p.subjectAs(t.TID, name)
}

// subject is who p is now, as its main thread (a call that knows no thread).
func (p *Process) subject() *audit.Subject {
	p.mu.Lock()
	name := comm(p.Path)
	p.mu.Unlock()
	return p.subjectAs(p.PID, name)
}

func (p *Process) subjectAs(tid int, comm string) *audit.Subject {
	p.mu.Lock()
	c, ctty, none := p.cred, p.ctty, p.noCtty
	s := &audit.Subject{PID: p.PID, TID: tid, PPID: p.PPID, Exe: p.Path, Comm: comm,
		UID: c.UID[idReal], EUID: c.UID[idEff], SUID: c.UID[idSaved], FSUID: c.UID[idFS],
		GID: c.GID[idReal], EGID: c.GID[idEff], SGID: c.GID[idSaved], FSGID: c.GID[idFS],
		AUID: p.auid, SES: p.ses}
	if c.User == nil { // W41-S08: a user namespace's capabilities never reach /dev/audit
		s.CapEff = c.Caps.eff()
	} else {
		id := c.User.fromKernel(c.UID[idReal], false) // and its records name its uid there too
		s.NSUID = &id
	}
	p.mu.Unlock()
	s.TTY = p.sys.ttyName(ctty, none)
	s.Jail = p.jailName() // W39-S08
	return s
}

// jailName is the jail p runs in: its cgroup's name below /jails (jail
// run's), else, in a container (a UTS and a cgroup namespace of its own:
// podman's, W41-S10, ADR-0019), its hostname, which podman sets to the
// container's name (containers.conf's container_name_as_hostname); "" outside one.
func (p *Process) jailName() string {
	for x := p.cg.Load(); x != nil && x.Parent() != nil; x = x.Parent() {
		if par := x.Parent(); par.Parent() != nil && par.Parent().Parent() == nil && par.Name() == "jails" {
			return x.Name()
		}
	}
	j := p.jail()
	if j.cg == nil || j.uts == p.sys.rootJail.uts {
		return ""
	}
	j.uts.mu.Lock()
	defer j.uts.mu.Unlock()
	return j.uts.hostname
}

// subjectIDs are a subject's ids as one comparable value (cred_before, cred_after).
type subjectIDs struct {
	UID  [4]uint32 `json:"uid"`
	GID  [4]uint32 `json:"gid"`
	AUID uint32    `json:"auid"`
}

func subjIDs(s *audit.Subject) subjectIDs {
	return subjectIDs{UID: [4]uint32{s.UID, s.EUID, s.SUID, s.FSUID},
		GID: [4]uint32{s.GID, s.EGID, s.SGID, s.FSGID}, AUID: s.AUID}
}

// ttyName names a controlling terminal: "tty1" for the console, "pts/N",
// or "(none)" after setsid.
func (s *System) ttyName(t *tty.TTY, none bool) string {
	if none {
		return "(none)"
	}
	nr, _ := s.ttyOf(t)
	if nr == ttyConsoleNr {
		return "tty1"
	}
	return fmt.Sprintf("pts/%d", nr&0xFF|nr>>20<<8)
}
