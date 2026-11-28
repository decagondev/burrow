package proc

// audit.go - system calls recorded for kernel/audit (W37-S02). Every call
// of every path (handle, quick, a traced call) goes through
// Thread.syscall, so the one test here is Filter.Wants: with no rule an
// atomic load. A recorded call becomes one record: the subject (ids, the
// login uid and session, comm, exe, tty), the call's number, first four
// arguments and result, and what auditargs.go reads from its arguments
// before the call (paths, a socket address, execve's argv) and after it
// (an accepted peer); credentials before and after when the call changed
// them; "denied" for EACCES and EPERM. Never changes what a call does.
// Docs: docs/04-plan/waves/WAVE-37-audit.md.

import (
	"fmt"
	"syscall"

	"burrow/kernel/audit"
	"burrow/kernel/tty"
)

// SetAudit gives the system its log (nil: no audit, every call unrecorded).
func (s *System) SetAudit(l *audit.Log) { s.audit = l }

// Audit is the system's log, or nil.
func (s *System) Audit() *audit.Log { return s.audit }

// audited runs a call the filter asked for and records it.
func (t *Thread) audited(nr uint64, a [6]uint64) (int64, bool) {
	p := t.p
	f := audit.Fields{"syscall": nr, "args": []string{hex(a[0]), hex(a[1]), hex(a[2]), hex(a[3])}}
	p.auditBefore(nr, a, f)
	subj := t.subject()
	before := subjIDs(subj)
	res, exited := t.run(nr, a)
	f["result"], f["success"] = res, res >= 0
	if res == -int64(syscall.EACCES) || res == -int64(syscall.EPERM) {
		f["denied"] = true
	}
	if !exited {
		p.auditAfter(nr, a, res, f)
		after := t.subject()
		if ai := subjIDs(after); ai != before {
			f["cred_before"], f["cred_after"] = before, ai
		}
		subj = after // an execve's new exe and comm
	}
	p.sys.audit.Emit(audit.TypeSyscall, subj, f)
	return res, exited
}

func hex(v uint64) string { return fmt.Sprintf("%#x", v) }

// subject is who t is now.
func (t *Thread) subject() *audit.Subject {
	p := t.p
	p.mu.Lock()
	c, comm, ctty, none := p.cred, t.nameLocked(), p.ctty, p.noCtty
	s := &audit.Subject{PID: p.PID, TID: t.TID, PPID: p.PPID, Exe: p.Path, Comm: comm,
		UID: c.UID[idReal], EUID: c.UID[idEff], SUID: c.UID[idSaved], FSUID: c.UID[idFS],
		GID: c.GID[idReal], EGID: c.GID[idEff], SGID: c.GID[idSaved], FSGID: c.GID[idFS],
		AUID: p.auid, SES: p.ses}
	p.mu.Unlock()
	s.TTY = p.sys.ttyName(ctty, none)
	return s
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
