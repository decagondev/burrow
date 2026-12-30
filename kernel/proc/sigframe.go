package proc

import "encoding/binary"

// The Linux x86-64 signal frame, built on the user stack when a handler
// runs and read back by rt_sigreturn (arch/x86/include/uapi/asm/sigcontext.h,
// ucontext.h, siginfo.h):
//
//	rsp ->  pretcode (the SA_RESTORER trampoline)       8
//	        struct ucontext                             304
//	          uc_flags, uc_link, uc_stack(24)
//	          uc_mcontext = struct sigcontext           256
//	          uc_sigmask                                8
//	        struct siginfo                              128
//	above the frame, 64-byte aligned: uc_mcontext.fpstate, the FXSAVE area and,
//	with AVX, the XSAVE header and AVX part after it (sigavx.go, BUG-0320)
const (
	ucOffset     = 8
	ucMcontext   = 40 // in the ucontext
	ucSigmask    = 296
	ucSize       = 304
	infoOffset   = ucOffset + ucSize
	frameSize    = infoOffset + 128
	redZone      = 128
	fxSize       = 512
	scFPState    = 184 // in the sigcontext
	scEflags     = 136
	scCSGSFSSS   = 144
	scErr        = 152
	scTrapno     = 160
	scOldmask    = 168
	scCR2        = 176
	siAddrOffset = 16 // si_addr (faults) / si_pid (kill) in the siginfo
)

// sigcontext order: r8..r15, rdi, rsi, rbp, rbx, rdx, rax, rcx, rsp, rip.
func scRegs(r *Regs) []*uint64 {
	return []*uint64{&r.R8, &r.R9, &r.R10, &r.R11, &r.R12, &r.R13, &r.R14, &r.R15,
		&r.RDI, &r.RSI, &r.RBP, &r.RBX, &r.RDX, &r.RAX, &r.RCX, &r.RSP, &r.RIP}
}

// sigInfo describes why a signal came.
type sigInfo struct {
	signo, code int32
	pid         int32  // kill: the sender
	status      int32  // SIGCHLD: the exit code or the signal (W35-S01)
	uid         uint32 // kill: the sender's real uid (W19-S03)
	addr        uint64 // faults: the address; SIGSYS: si_call_addr
	what        string // faults: for the log ("page fault")
	trapno      uint64 // faults: the vector, the frame's trapno (W44-S01)
	faultErr    uint64 // faults: the error code, the frame's err
	cr2         uint64 // page faults: the address, the frame's cr2
	sysNr       int32  // SIGSYS from seccomp (W38-S02): si_syscall, si_arch, si_errno
	sysArch     uint32
	errno       int32
	timerID     int32 // SI_TIMER (W46-S03): si_tid, si_overrun, si_value
	overrun     int32
	value       uint64
	queued      bool // sigqueue's: the sender's own siginfo (sigqueue.go)
}

// altStack is a thread's sigaltstack (size 0: none).
type altStack struct{ sp, size uint64 }

func (a altStack) holds(rsp uint64) bool { return a.size != 0 && rsp >= a.sp && rsp < a.sp+a.size }

// pushFrame writes the frame for a handler of signal sig below r.RSP (or,
// with SA_ONSTACK and an alternate stack the thread is not already on, at
// its top) and returns the registers the handler starts with.
// putSiginfo writes info as a struct siginfo (128 bytes) at si: si_signo,
// si_code, and si_addr for a fault or si_pid and si_uid for a sender. The
// signal frame and rt_sigtimedwait (sigwait.go, W29-S01) both use it.
func putSiginfo(si []byte, info sigInfo) {
	le := binary.LittleEndian
	le.PutUint32(si[0:], uint32(info.signo))
	le.PutUint32(si[8:], uint32(info.code))
	if info.queued { // struct _rt
		le.PutUint32(si[4:], uint32(info.errno))
		le.PutUint32(si[siAddrOffset:], uint32(info.pid))
		le.PutUint32(si[siAddrOffset+4:], info.uid)
		le.PutUint64(si[siAddrOffset+8:], info.value)
	} else if info.signo == sigSYS && info.code == sysSECCOMP { // struct _sigsys
		le.PutUint32(si[4:], uint32(info.errno))
		le.PutUint64(si[siAddrOffset:], info.addr)
		le.PutUint32(si[siAddrOffset+8:], uint32(info.sysNr))
		le.PutUint32(si[siAddrOffset+12:], info.sysArch)
	} else if info.code == siTimer { // struct _timer
		le.PutUint32(si[siAddrOffset:], uint32(info.timerID))
		le.PutUint32(si[siAddrOffset+4:], uint32(info.overrun))
		le.PutUint64(si[siAddrOffset+8:], info.value)
	} else if info.addr != 0 {
		le.PutUint64(si[siAddrOffset:], info.addr)
	} else {
		le.PutUint32(si[siAddrOffset:], uint32(info.pid))
		le.PutUint32(si[siAddrOffset+4:], info.uid) // si_uid
		if info.signo == sigCHLD {
			le.PutUint32(si[siAddrOffset+8:], uint32(info.status)) // si_status
		}
	}
}

func (p *Process) pushFrame(r Regs, sig int, act sigaction, oldMask uint64, info sigInfo, alt altStack, avx []byte) (Regs, error) {
	top := r.RSP - redZone
	if act.flags&saOnstack != 0 && alt.size != 0 && !alt.holds(r.RSP) {
		top = alt.sp + alt.size
	}
	fp, ucFlags := fpState(&r, avx)
	fx := (top - uint64(len(fp))) &^ 63
	sp := ((fx - frameSize) &^ 15) - 8 // as if a call pushed the return address
	if alt.size != 0 && alt.holds(top-1) && sp < alt.sp {
		return r, ErrFault // the alternate stack is too small: Linux kills the thread too
	}
	if err := p.mem.CopyOut(fx, fp); err != nil {
		return r, err
	}
	f := make([]byte, frameSize)
	le := binary.LittleEndian
	le.PutUint64(f[0:], act.restorer)
	uc := f[ucOffset:] // uc_stack: the alternate stack, as sigaltstack would report it
	le.PutUint64(uc[0:], ucFlags)
	le.PutUint64(uc[16:], alt.sp)
	if alt.size == 0 {
		le.PutUint32(uc[24:], ssDisable)
	}
	le.PutUint64(uc[32:], alt.size)
	mc := f[ucOffset+ucMcontext:]
	for i, reg := range scRegs(&r) {
		le.PutUint64(mc[8*i:], *reg)
	}
	le.PutUint64(mc[scEflags:], r.RFLAGS)
	le.PutUint64(mc[scCSGSFSSS:], 0x2B|0x23<<48) // cs, gs, fs, ss
	le.PutUint64(mc[scErr:], info.faultErr)
	le.PutUint64(mc[scTrapno:], info.trapno)
	le.PutUint64(mc[scOldmask:], oldMask)
	le.PutUint64(mc[scCR2:], info.cr2)
	le.PutUint64(mc[scFPState:], fx)
	le.PutUint64(f[ucOffset+ucSigmask:], oldMask)
	putSiginfo(f[infoOffset:], info)
	if err := p.mem.CopyOut(sp, f); err != nil {
		return r, err
	}
	h := r // keeps FS and the FPU image (the handler starts from the same state)
	h.RIP, h.RSP = act.handler, sp
	h.RDI, h.RSI, h.RDX, h.RAX = uint64(sig), sp+infoOffset, sp+ucOffset, 0
	h.RFLAGS &^= 1 << 10 // DF clear, as the ABI requires at a call
	return h, nil
}

// popFrame reads back the context rt_sigreturn restores: the registers and
// FPU state from the ucontext at rsp (the handler's `ret` popped pretcode),
// and the signal mask saved with them; avx is what setAVXState takes.
func (p *Process) popFrame(cur Regs) (r Regs, avx []byte, mask uint64, err error) {
	uc := make([]byte, ucSize)
	if err := p.mem.CopyIn(cur.RSP, uc); err != nil {
		return cur, nil, 0, err
	}
	le := binary.LittleEndian
	r = cur
	mc := uc[ucMcontext:]
	for i, reg := range scRegs(&r) {
		*reg = le.Uint64(mc[8*i:])
	}
	r.RFLAGS = le.Uint64(mc[scEflags:])
	if fx := le.Uint64(mc[scFPState:]); fx != 0 {
		if err := p.mem.CopyIn(fx, r.FX[:]); err != nil {
			return cur, nil, 0, err
		}
		if avx, err = p.readAVX(fx, r.FX[:]); err != nil {
			return cur, nil, 0, err
		}
	}
	return r, avx, le.Uint64(uc[ucSigmask:]), nil
}
