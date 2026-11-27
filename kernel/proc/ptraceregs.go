package proc

// ptraceregs.go - a stopped tracee's registers for its tracer (W35-S02):
// PTRACE_GETREGS/SETREGS (struct user_regs_struct), PEEKUSER/POKEUSER
// (struct user: the registers, and u_debugreg, kept but never armed: no
// hardware breakpoints in W35), GETFPREGS/SETFPREGS (the FXSAVE area) and
// GETREGSET/SETREGSET with NT_PRSTATUS, NT_PRFPREG and NT_X86_XSTATE (the
// legacy area with XCR0 at byte 464, the XSAVE header, the AVX upper
// halves through nu_uthread_xstate). The registers are the stop's copy
// (ptracestop.go), written to the thread when it goes on; the AVX part is
// the nucleus's, read and written at once. Must never: let a value the
// nucleus would refuse reach it (RIP, RSP and the FS base stay user
// addresses: EIO). Docs: WAVE-35-debugging.md (S02).

import (
	"encoding/binary"
	"syscall"
)

const (
	userRegsBytes   = 27 * 8 // struct user_regs_struct
	fpRegsBytes     = 512    // struct user_fpregs_struct: FXSAVE
	debugRegsOffset = 848    // offsetof(struct user, u_debugreg)
	xstateBytes     = fpRegsBytes + XStateBytes
	xcr0Offset      = 464 // the XCR0 the kernel puts in the legacy area's software bytes

	ntPrstatus = 1 // regset types
	ntPrfpreg  = 2
	ntX86State = 0x202

	userCS, userSS = 0x33, 0x2B // what Linux reports; Burrow's own selectors never show
	dr7Enables     = 0xFF       // DR7's L0-G3 bits: arming a breakpoint
)

// ptraceData serves the requests that read or write a stopped tracee.
func (p *Process) ptraceData(tr *Thread, req, addr, data uint64) int64 {
	switch req {
	case ptPeekText, ptPeekData:
		var b [8]byte
		if tr.p.mem.CopyIn(addr, b[:]) != nil {
			return -int64(syscall.EIO)
		}
		return p.putWord(data, binary.LittleEndian.Uint64(b[:]))
	case ptPokeText, ptPokeData:
		var b [8]byte
		binary.LittleEndian.PutUint64(b[:], data)
		if tr.p.mem.poke(addr, b[:]) != nil {
			return -int64(syscall.EIO)
		}
		return 0
	case ptPeekUser:
		v, e := tr.peekUser(addr)
		if e != 0 {
			return e
		}
		return p.putWord(data, v)
	case ptPokeUser:
		return tr.pokeUser(addr, data)
	case ptGetRegs, ptGetFPRegs:
		b := tr.regBytes(req == ptGetFPRegs)
		if b == nil {
			return -int64(syscall.ESRCH)
		}
		return errno(p.mem.CopyOut(data, b))
	case ptSetRegs, ptSetFPRegs:
		n := userRegsBytes
		if req == ptSetFPRegs {
			n = fpRegsBytes
		}
		b := make([]byte, n)
		if err := p.mem.CopyIn(data, b); err != nil {
			return errno(err)
		}
		return tr.setRegBytes(req == ptSetFPRegs, b)
	case ptGetRegset, ptSetRegset:
		return p.regset(tr, req == ptSetRegset, addr, data)
	}
	return -int64(syscall.EIO)
}

// withStop runs f on tr's stop under its process's lock; ESRCH if it has
// been let go meanwhile.
func (tr *Thread) withStop(f func(st *traceStop) int64) int64 {
	tr.p.mu.Lock()
	defer tr.p.mu.Unlock()
	st := tr.stoppedForTracerLocked()
	if st == nil {
		return -int64(syscall.ESRCH)
	}
	return f(st)
}

// userRegs is st's registers as struct user_regs_struct.
func (st *traceStop) userRegs() [27]uint64 {
	r := &st.regs
	flags := r.RFLAGS
	if st.forcedTF { // W35-S03: the tracer's single step is not the program's
		flags &^= rflagsTF
	}
	return [27]uint64{r.R15, r.R14, r.R13, r.R12, r.RBP, r.RBX, r.R11, r.R10, r.R9, r.R8,
		r.RAX, r.RCX, r.RDX, r.RSI, r.RDI, uint64(st.orig), r.RIP, userCS, flags, r.RSP, userSS,
		r.FSBase, 0, 0, 0, 0, 0}
}

// setUserRegs takes v (user_regs_struct) into st; the segments and the GS
// base are not Burrow's to change and are ignored.
func (st *traceStop) setUserRegs(v [27]uint64, t *Thread) int64 {
	if v[16] >= UserTop || v[19] >= UserTop || v[21] >= UserTop {
		return -int64(syscall.EIO)
	}
	r := &st.regs
	r.R15, r.R14, r.R13, r.R12, r.RBP, r.RBX, r.R11, r.R10, r.R9, r.R8 = v[0], v[1], v[2], v[3], v[4], v[5], v[6], v[7], v[8], v[9]
	r.RAX, r.RCX, r.RDX, r.RSI, r.RDI = v[10], v[11], v[12], v[13], v[14]
	switch flags := v[18]; { // Linux's set_flags: a TF the tracer sets is its own to keep
	case flags&rflagsTF != 0:
		st.forcedTF = false
	case st.forcedTF:
		v[18] |= rflagsTF
	}
	t.forcedTF = st.forcedTF
	st.orig, r.RIP, r.RFLAGS, r.RSP, r.FSBase = int64(v[15]), v[16], v[18], v[19], v[21]
	t.fs = r.FSBase // what clone and fork give a child (p.mu held)
	return 0
}

// regBytes is GETREGS' or (fp) GETFPREGS' answer.
func (tr *Thread) regBytes(fp bool) []byte {
	var out []byte
	tr.withStop(func(st *traceStop) int64 {
		if fp {
			out = append([]byte(nil), st.regs.FX[:]...)
			return 0
		}
		out = make([]byte, userRegsBytes)
		for i, v := range st.userRegs() {
			binary.LittleEndian.PutUint64(out[i*8:], v)
		}
		return 0
	})
	return out
}

// setRegBytes is SETREGS or (fp) SETFPREGS from b.
func (tr *Thread) setRegBytes(fp bool, b []byte) int64 {
	return tr.withStop(func(st *traceStop) int64 {
		if fp {
			copy(st.regs.FX[:], b)
			return 0
		}
		var v [27]uint64
		for i := range v {
			v[i] = binary.LittleEndian.Uint64(b[i*8:])
		}
		return st.setUserRegs(v, tr)
	})
}

// peekUser reads struct user at off: a register, a debug register, or 0.
func (tr *Thread) peekUser(off uint64) (uint64, int64) {
	if off%8 != 0 || off >= debugRegsOffset+8*8 {
		return 0, -int64(syscall.EIO)
	}
	var v uint64
	e := tr.withStop(func(st *traceStop) int64 {
		switch {
		case off < userRegsBytes:
			v = st.userRegs()[off/8]
		case off >= debugRegsOffset:
			v = tr.debugRegs[(off-debugRegsOffset)/8]
		}
		return 0
	})
	return v, e
}

// pokeUser writes struct user at off: a register, or a debug register
// that arms nothing (EIO for DR7 with an enable bit: gdb then watches by
// stepping).
func (tr *Thread) pokeUser(off, v uint64) int64 {
	if off%8 != 0 || off >= debugRegsOffset+8*8 || off >= userRegsBytes && off < debugRegsOffset {
		return -int64(syscall.EIO)
	}
	return tr.withStop(func(st *traceStop) int64 {
		if off >= debugRegsOffset {
			i := (off - debugRegsOffset) / 8
			if i == 7 && v&dr7Enables != 0 {
				return -int64(syscall.EIO)
			}
			tr.debugRegs[i] = v
			return 0
		}
		u := st.userRegs()
		u[off/8] = v
		return st.setUserRegs(u, tr)
	})
}

// regset is PTRACE_GETREGSET or SETREGSET of type nt through the iovec at
// iovVA, whose length a read sets to what it wrote.
func (p *Process) regset(tr *Thread, set bool, nt, iovVA uint64) int64 {
	var iov [16]byte
	if err := p.mem.CopyIn(iovVA, iov[:]); err != nil {
		return errno(err)
	}
	base, n := binary.LittleEndian.Uint64(iov[:]), binary.LittleEndian.Uint64(iov[8:])
	size := map[uint64]int{ntPrstatus: userRegsBytes, ntPrfpreg: fpRegsBytes, ntX86State: xstateBytes}[nt]
	xs, hasX := p.sys.nu.(XStater)
	if size == 0 || nt == ntX86State && !hasX {
		return -int64(syscall.EINVAL)
	}
	if set {
		b := make([]byte, size)
		if nt == ntX86State && n < uint64(size) {
			return -int64(syscall.EFAULT) // Linux wants all of an XSAVE area
		}
		b = b[:min(n, uint64(size))]
		if err := p.mem.CopyIn(base, b); err != nil {
			return errno(err)
		}
		return tr.setRegset(nt, b, xs)
	}
	b, e := tr.getRegset(nt, xs)
	if e != 0 {
		return e
	}
	b = b[:min(n, uint64(len(b)))]
	if err := p.mem.CopyOut(base, b); err != nil {
		return errno(err)
	}
	binary.LittleEndian.PutUint64(iov[8:], uint64(len(b)))
	return errno(p.mem.CopyOut(iovVA, iov[:]))
}

// getRegset is regset type nt of tr's stop.
func (tr *Thread) getRegset(nt uint64, xs XStater) ([]byte, int64) {
	switch nt {
	case ntPrstatus:
		return tr.regBytes(false), 0
	case ntPrfpreg:
		return tr.regBytes(true), 0
	}
	var out []byte
	e := tr.withStop(func(st *traceStop) int64 {
		var x [XStateBytes]byte
		mask, err := xs.XState(tr.nt, &x, false)
		if err != nil {
			return -int64(syscall.EINVAL) // no AVX state: no such regset
		}
		out = make([]byte, xstateBytes)
		copy(out, st.regs.FX[:])
		clear(out[xcr0Offset:fpRegsBytes])
		binary.LittleEndian.PutUint64(out[xcr0Offset:], mask)
		copy(out[fpRegsBytes:], x[:])
		return 0
	})
	return out, e
}

// setRegset writes b, regset type nt, into tr's stop (and, for the XSAVE
// area, the nucleus's AVX state).
func (tr *Thread) setRegset(nt uint64, b []byte, xs XStater) int64 {
	switch nt {
	case ntPrstatus:
		full := tr.regBytes(false)
		if full == nil {
			return -int64(syscall.ESRCH)
		}
		copy(full, b)
		return tr.setRegBytes(false, full)
	case ntPrfpreg:
		full := tr.regBytes(true)
		if full == nil {
			return -int64(syscall.ESRCH)
		}
		copy(full, b)
		return tr.setRegBytes(true, full)
	}
	return tr.withStop(func(st *traceStop) int64 {
		var x [XStateBytes]byte
		mask, err := xs.XState(tr.nt, &x, false)
		if err != nil {
			return -int64(syscall.EINVAL)
		}
		if binary.LittleEndian.Uint64(b[fpRegsBytes:])&^mask != 0 {
			return -int64(syscall.EINVAL) // XSTATE_BV beyond what the kernel keeps
		}
		copy(x[:], b[fpRegsBytes:])
		if _, err := xs.XState(tr.nt, &x, true); err != nil {
			return errno(err)
		}
		legacy := st.regs.FX
		copy(legacy[:xcr0Offset], b[:xcr0Offset]) // the software bytes are the kernel's
		st.regs.FX = legacy
		return 0
	})
}
