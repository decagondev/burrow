package proc

// loginuid.go - the login uid and session a process carries for audit
// (W37-S02), as Linux's /proc/<pid>/loginuid and sessionid: unset
// (4294967295) until a login program (busybox login, su, dropbear) writes
// the user's uid to /proc/self/loginuid, which also starts a new session;
// fork keeps both, so everything a user starts carries who logged in,
// whatever uid it becomes. Only root may write, and only its own: there
// are no capabilities yet (CAP_AUDIT_CONTROL), so root may set it again,
// and that is recorded like any write. Never read by permission checks.
// Docs: docs/04-plan/waves/WAVE-37-audit.md.

import (
	"io/fs"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"

	"burrow/kernel/audit"
)

var lastSession atomic.Uint32

// loginTarget says whether name is proc/<pid>/loginuid, and for whom.
func (p *Process) loginTarget(name string) (pid int, is bool) {
	parts := p.procParts(name) // BUG-0229: wherever its /proc is mounted
	if len(parts) != 3 || parts[0] != "proc" || parts[2] != "loginuid" {
		return 0, false
	}
	pid, err := strconv.Atoi(parts[1])
	return pid, err == nil
}

// openLogin opens a loginuid file for writing (EPERM unless a holder of
// CAP_AUDIT_CONTROL writes its own).
func (p *Process) openLogin(name string) (fs.File, int64, bool) {
	pid, is := p.loginTarget(name)
	if !is {
		return nil, 0, false
	}
	if c := p.Cred(); p.in(pid) != p.PID || !c.capable(capAuditControl) { // W41-S05: its number in its pid namespace
		return nil, -int64(syscall.EPERM), true
	}
	return &loginFile{p: p}, 0, true
}

// setLogin gives p the login uid and a new session; Unset clears both.
func (p *Process) setLogin(auid uint32) {
	ses := audit.Unset
	if auid != audit.Unset {
		ses = lastSession.Add(1)
	}
	p.mu.Lock()
	p.auid, p.ses = auid, ses
	p.mu.Unlock()
}

// Login is p's login uid and session (procfs).
func (p *Process) Login() (auid, ses uint32) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.auid, p.ses
}

// loginFile is an open loginuid: a write of a decimal uid sets it.
type loginFile struct{ p *Process }

func (l *loginFile) Write(b []byte) (int, error) {
	v, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 32)
	if err != nil {
		return 0, syscall.EINVAL
	}
	l.p.setLogin(uint32(v))
	return len(b), nil
}
func (l *loginFile) Read([]byte) (int, error)   { return 0, syscall.EBADF }
func (l *loginFile) Close() error               { return nil }
func (l *loginFile) Stat() (fs.FileInfo, error) { return anonInfo("loginuid"), nil }
