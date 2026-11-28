package proc

// secdecide.go - what a thread's seccomp chain does to a call (W38-S02),
// as Linux's __secure_computing: strict mode kills on anything but read,
// write, exit and rt_sigreturn; a filter's answer ALLOWs, LOGs (an audit
// record, then the call), answers ERRNO without running it, TRAPs (a
// SIGSYS that cannot be blocked or ignored, RAX the call's number again),
// TRACEs (a PTRACE_EVENT_SECCOMP stop for a tracer that asked, which may
// skip or change the call; ENOSYS without one), or kills the thread or the
// process with SIGSYS. Kills are always recorded; TRAP, ERRNO and TRACE
// when the filter that decided was installed with SECCOMP_FILTER_FLAG_LOG.
// Never answers on the dispatcher what needs a signal, a stop or a death:
// quickAllowed sends those calls to handle.

import (
	"fmt"
	"syscall"

	"burrow/kernel/audit"
	"burrow/kernel/seccomp"
)

const (
	optTraceSeccomp = 0x80 // PTRACE_O_TRACESECCOMP
	eventSeccomp    = 7    // PTRACE_EVENT_SECCOMP
	sysSECCOMP      = 1    // si_code of SIGSYS: SYS_SECCOMP
	sigSYS          = 31
	maxErrno        = 4095
)

// strictCalls are what SECCOMP_MODE_STRICT allows.
var strictCalls = map[uint64]bool{0: true, 1: true, 60: true, 15: true} // read, write, exit, rt_sigreturn

// quickAllowed says whether the dispatcher may answer call nr of t:
// nothing filters it, or its chain allows it outright.
func (t *Thread) quickAllowed(nr uint64, a [6]uint64) bool {
	st := t.secLoad()
	switch {
	case st == nil || st.mode == 0:
		return true
	case st.mode == secModeStrict:
		return strictCalls[nr]
	}
	d := seccomp.Data{NR: int32(nr), Arch: seccomp.ArchX86_64, Args: a}
	if st.filter.Allowed(&d) {
		return true
	}
	if st.filter.NeedsIP {
		return false
	}
	ret, _ := st.filter.Decide(&d)
	return seccomp.Action(ret) == seccomp.RetAllow
}

// secVerdict is what the chain made of a call: run it (possibly changed
// by a tracer) or answer res; exited when the thread is gone.
type secVerdict struct {
	run    bool
	nr     uint64
	args   [6]uint64
	res    int64
	exited bool
}

// seccompCheck applies t's chain to call nr with args a.
func (t *Thread) seccompCheck(nr uint64, a [6]uint64) secVerdict {
	st := t.secLoad()
	pass := secVerdict{run: true, nr: nr, args: a}
	switch {
	case st == nil || st.mode == 0:
		return pass
	case st.mode == secModeStrict:
		if strictCalls[nr] {
			return pass
		}
		t.secRecord(nr, 0, sigKILL, 0)
		t.p.exit(0, sigKILL, fmt.Sprintf("seccomp strict mode: call %d", nr))
		return secVerdict{exited: true}
	}
	d := seccomp.Data{NR: int32(nr), Arch: seccomp.ArchX86_64, Args: a}
	var ip uint64
	if st.filter.NeedsIP || !st.filter.Allowed(&d) {
		var r Regs
		if t.p.sys.nu.Regs(t.nt, &r, false) == nil {
			ip = r.RIP
		}
		d.IP = ip
	}
	ret, by := st.filter.Decide(&d)
	logged := by != nil && by.Log
	data := ret & seccomp.RetData
	switch seccomp.Action(ret) {
	case seccomp.RetAllow:
		return pass
	case seccomp.RetLog:
		t.secRecord(nr, ret, 0, ip)
		return pass
	case seccomp.RetErrno:
		if logged {
			t.secRecord(nr, ret, 0, ip)
		}
		return secVerdict{res: -int64(min(data, maxErrno))}
	case seccomp.RetTrap:
		if logged {
			t.secRecord(nr, ret, sigSYS, ip)
		}
		t.forceSig(sigSYS, sigInfo{signo: sigSYS, code: sysSECCOMP, addr: ip, sysNr: int32(nr),
			sysArch: seccomp.ArchX86_64, errno: int32(data), what: "seccomp trap"})
		return secVerdict{res: int64(nr)} // syscall_rollback: RAX is the number again
	case seccomp.RetTrace:
		if logged {
			t.secRecord(nr, ret, 0, ip)
		}
		return t.secTrace(st, nr, uint64(data))
	case seccomp.RetKillThread:
		t.secRecord(nr, ret, sigSYS, ip)
		if len(t.p.live()) > 1 {
			t.exitThread(0) // the others live on
			return secVerdict{exited: true}
		}
	default: // KILL_PROCESS, and any action Linux does not know
		t.secRecord(nr, ret, sigSYS, ip)
	}
	t.p.exit(0, sigSYS, fmt.Sprintf("seccomp: call %d", nr))
	return secVerdict{exited: true}
}

// secTrace is SECCOMP_RET_TRACE: a stop for a tracer that asked for it,
// which may skip the call (orig_rax -1, its RAX the answer) or change it;
// the chain then decides the new call again, TRACE meaning ALLOW now.
func (t *Thread) secTrace(st *secState, nr, data uint64) secVerdict {
	s := t.p.sys
	s.mu.Lock()
	asked := t.tracer != nil && t.options&optTraceSeccomp != 0
	s.mu.Unlock()
	if !asked {
		return secVerdict{res: -int64(syscall.ENOSYS)}
	}
	var r Regs
	if s.nu.Regs(t.nt, &r, false) != nil {
		return secVerdict{exited: true}
	}
	t.p.mu.Lock()
	t.eventMsg = data // PTRACE_GETEVENTMSG: the filter's SECCOMP_RET_DATA
	t.p.mu.Unlock()
	r.RAX = negErrno(int64(syscall.ENOSYS))
	orig := int64(nr)
	cmd, alive := t.stopForTracerCmd(&r, &orig, sigTRAP, eventSeccomp, tstopEvent,
		sigInfo{signo: sigTRAP, code: int32(sigTRAP | eventSeccomp<<8)})
	if !alive {
		return secVerdict{exited: true}
	}
	if cmd.sig != 0 && !cmd.own {
		t.send(cmd.sig, sigInfo{signo: int32(cmd.sig), code: siKernel})
	}
	t.resume(&r)  // the tracer's registers, before the call reads them
	if orig < 0 { // skipped: the tracer's RAX is the answer
		return secVerdict{res: int64(r.RAX)}
	}
	nr = uint64(orig)
	args := [6]uint64{r.RDI, r.RSI, r.RDX, r.R10, r.R8, r.R9}
	d := seccomp.Data{NR: int32(nr), Arch: seccomp.ArchX86_64, IP: r.RIP, Args: args}
	ret, _ := st.filter.Decide(&d)
	if a := seccomp.Action(ret); a != seccomp.RetAllow && a != seccomp.RetTrace && a != seccomp.RetLog {
		return t.seccompCheck(nr, args) // refused after all: its own action
	}
	return secVerdict{run: true, nr: nr, args: args}
}

// forceSig is force_sig_info: sig is delivered even if t blocks or ignores
// it (unblocked, and back to its default action if ignored).
func (t *Thread) forceSig(sig int, info sigInfo) {
	p := t.p
	p.mu.Lock()
	if p.actions[sig].handler == sigIGN {
		p.actions[sig] = sigaction{}
	}
	t.sigMask &^= bit(sig)
	p.mu.Unlock()
	t.send(sig, info)
}

// secRecord is an AUDIT_SECCOMP record of call nr's answer ret (sig the
// signal it sends, ip where the call was made).
func (t *Thread) secRecord(nr uint64, ret uint32, sig int, ip uint64) {
	l := t.p.sys.audit
	if l == nil || l.Enabled() == 0 {
		return
	}
	l.Emit(audit.TypeSeccomp, t.subject(), audit.Fields{"syscall": nr, "arch": fmt.Sprintf("%x", seccomp.ArchX86_64),
		"code": fmt.Sprintf("%#x", ret), "sig": sig, "ip": fmt.Sprintf("%#x", ip)})
}
