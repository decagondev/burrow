package proc

// wx.go - W^X for programs (W38-S05): a mapping may be writable or
// executable, not both at once. mmap and mprotect ask wxCheck; kargs
// wx=off|log|enforce (System.SetWX) says whether such a request is let
// through, let through and recorded, or refused with EACCES. Changing a
// written page to executable in a second mprotect is allowed (a JIT's
// write-then-protect). A program whose ELF has a `.note.burrow.wxneeded`
// section (V8's code space, which is writable and executable at once) is
// exempt from execve to its next execve. Each first request of a process
// is a log line and every one an audit `wx` record. Never applies to the
// Go kernel or to device memory.
// Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S05).

import (
	"path"
	"syscall"

	"burrow/kernel/audit"
)

// W^X's modes.
const (
	WXOff = iota
	WXLog
	WXEnforce
)

// WXNote is the section that exempts a program.
const WXNote = ".note.burrow.wxneeded"

// SetWX sets W^X's mode for every later request.
func (s *System) SetWX(mode int) { s.wx.Store(int32(mode)) }

// ParseWX reads kargs wx='s value.
func ParseWX(v string) (int, bool) {
	switch v {
	case "off":
		return WXOff, true
	case "log":
		return WXLog, true
	case "enforce":
		return WXEnforce, true
	}
	return 0, false
}

// wxCheck is W^X's answer to call nr asking for prot: 0, or -EACCES.
func (p *Process) wxCheck(op string, prot uint64) int64 {
	if prot&(protWrite|protExec) != protWrite|protExec {
		return 0
	}
	mode := int(p.sys.wx.Load())
	p.mu.Lock()
	exempt, first := p.wxNeeded, !p.wxSeen
	p.wxSeen = true
	p.mu.Unlock()
	if mode == WXOff || exempt {
		return 0
	}
	refused := mode == WXEnforce
	if first {
		p.sys.log.Warnf("pid %d (%s) asked for writable and executable memory (%s): %s",
			p.PID, path.Base(p.Path), op, map[bool]string{true: "refused", false: "allowed (wx=log)"}[refused])
	}
	if l := p.sys.audit; l != nil && l.Enabled() != 0 {
		l.Emit(audit.TypeWX, p.subject(), audit.Fields{"op": op, "refused": refused})
	}
	if refused {
		return -int64(syscall.EACCES)
	}
	return 0
}
