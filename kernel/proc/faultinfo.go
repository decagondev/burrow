package proc

// faultinfo.go - how a ring-3 fault the kernel does not answer is reported
// (W44-S01): the signal, si_code and si_addr, and the sigcontext's err,
// trapno and cr2, as Linux's arch/x86/mm/fault.c and kernel/traps.c give
// them, so that a runtime's handler (HotSpot's null checks and safepoint
// polls, CoreCLR's managed exceptions, Rust's guard page check) reads what
// it reads on Linux. Must never answer a fault (area.go's FaultIn does) nor
// decide whether a handler runs (signal.go's stopped does).
// Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md.

import (
	"fmt"
	"path"
)

// si_code values for faults (include/uapi/asm-generic/siginfo.h).
const (
	segvMapErr = 1 // no mapping at the address
	segvAccErr = 2 // a mapping that refuses the access
	busAdrAln  = 1
	busAdrErr  = 2 // past the end of a mapped file
	illIllOpn  = 2
	fpeIntDiv  = 1
)

// Exception vectors a ring-3 fault request carries (r.Vector()).
const (
	vecDivide  = 0
	vecDebug   = 1
	vecBreak   = 3
	vecInvalid = 6
	vecNoSeg   = 11
	vecStack   = 12
	vecGP      = 13
	vecPage    = 14
	vecX87     = 16
	vecAlign   = 17
	vecSIMD    = 19
)

// faultReport is the signal and siginfo for fault request r (Args: cr2, rip,
// the error code); bus: a page fault FaultIn answered FaultBus.
func (t *Thread) faultReport(r Request, bus bool) (int, sigInfo) {
	vec, cr2, rip := r.Vector(), r.Args[0], r.Args[1]
	sig, code, addr, what := sigSEGV, int32(siKernel), uint64(0), fmt.Sprintf("exception %d", vec)
	switch vec {
	case vecPage:
		sig, addr, what = sigSEGV, cr2, "page fault"
		code = t.p.mem.segvCode(cr2)
		if bus {
			sig, code, what = sigBUS, busAdrErr, "bus error"
		}
	case vecGP:
		what = "general protection fault"
	case vecInvalid:
		sig, code, addr, what = sigILL, illIllOpn, rip, "invalid opcode"
	case vecDivide:
		sig, code, addr, what = sigFPE, fpeIntDiv, rip, "divide error"
	case vecDebug: // its DR6 in the address's place (W35-S06), si_addr the RIP
		sig, code, addr, what = sigTRAP, t.debugTrap(cr2), rip, "trace trap" // TRAP_HWBKPT or TRAP_TRACE (W35-S03)
	case vecBreak:
		sig, what = sigTRAP, "trace trap"
	case vecNoSeg, vecStack:
		sig, what = sigBUS, "segment fault"
	case vecAlign:
		sig, code, what = sigBUS, busAdrAln, "alignment check"
	case vecX87, vecSIMD:
		sig, addr, what = sigFPE, rip, "floating-point exception"
	}
	info := sigInfo{signo: int32(sig), code: code, addr: addr, what: what, trapno: vec, faultErr: r.Args[2]}
	if vec == vecPage {
		info.cr2 = cr2
	}
	return sig, info
}

// segvCode is SIGSEGV's si_code for a page fault at va: SEGV_ACCERR when an
// area or a page is there (a protection fault, PROT_NONE and guard pages
// among them), SEGV_MAPERR when nothing is mapped, as Linux decides by VMA.
func (m *Mem) segvCode(va uint64) int32 {
	if va >= UserTop {
		return segvMapErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, backed := m.pages[pageDown(va)]; backed {
		return segvAccErr
	}
	if _, ok := m.areaAt(va); ok {
		return segvAccErr
	}
	return segvMapErr
}

// codeAt says which file the code at va was mapped from, for the line about
// a killed process: ", in libmpv.so.2 at 0x1234" (the offset in the file),
// as Linux's segfault line names it, or "" for memory of no named file.
func (m *Mem) codeAt(va uint64) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.areaAt(va)
	if !ok || a.name == "" {
		return ""
	}
	return fmt.Sprintf(", in %s at %#x", path.Base(a.name), uint64(a.off)+va-a.start)
}
