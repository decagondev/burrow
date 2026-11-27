package proc

// ptracedr.go - hardware breakpoints and watchpoints for a tracer
// (W35-S06): PEEKUSER and POKEUSER of struct user's u_debugreg. DR0-DR3
// are addresses, DR4 and DR5 do not exist (EIO), DR6 reads the bits of the
// tracee's last #DB (Linux's virtual DR6: which register hit, or a single
// step) and takes what the tracer writes, DR7 enables them with Linux's
// rules: an execute breakpoint is one byte, a watchpoint 1, 2, 4 or 8 bytes
// aligned to its length, no I/O breakpoints (EINVAL). DR0-DR3 and DR7 go to
// the nucleus (nu_uthread_debugregs), which loads them for that thread
// only; a #DB with a hit is SIGTRAP with TRAP_HWBKPT. Detach and execve
// clear them; a new thread has none. Must never: arm a register for a
// thread its tracer does not hold stopped. Docs: WAVE-35-debugging.md (S06),
// docs/02-architecture/NUCLEUS_ABI.md (0x1032).

import "syscall"

const (
	drAddrs     = 4       // DR0-DR3
	drStatus    = 6       // DR6
	drControl   = 7       // DR7
	dr7Enables  = 0xFF    // L0-L3 and G0-G3
	dr6Hits     = 0xF     // B0-B3
	dr6Step     = 1 << 14 // BS
	trapHwbkpt  = 4       // si_code of a hardware breakpoint's SIGTRAP
	userAddrTop = 0x7FFFFFFFF000
)

// peekDebug reads u_debugreg[i] of tr (held by its tracer).
func (tr *Thread) peekDebug(i uint64) uint64 { return tr.debugRegs[i] }

// pokeDebug writes u_debugreg[i] of tr: an address or DR7 is checked and
// handed to the nucleus, the old value kept on a refusal.
func (tr *Thread) pokeDebug(i, v uint64) int64 {
	switch {
	case i == 4 || i == 5:
		return -int64(syscall.EIO)
	case i == drStatus:
		tr.debugRegs[i] = v
		return 0
	case i < drAddrs && v >= userAddrTop:
		return -int64(syscall.EIO)
	}
	next := tr.debugRegs
	next[i] = v
	if e := checkDR7(next); e != 0 {
		return e
	}
	if e := tr.loadDebug(next); e != 0 {
		return e
	}
	tr.debugRegs = next
	return 0
}

// checkDR7 is Linux's rule for each enabled register of regs: its kind and
// length go together and its address is aligned to the length.
func checkDR7(regs [8]uint64) int64 {
	dr7 := regs[drControl]
	if dr7&^uint64(0xFFFF0000|dr7Enables|0x300) != 0 {
		return -int64(syscall.EINVAL)
	}
	for i := uint(0); i < drAddrs; i++ {
		if dr7>>(2*i)&3 == 0 {
			continue
		}
		rw, ln := dr7>>(16+4*i)&3, dr7>>(18+4*i)&3
		size := map[uint64]uint64{0: 1, 1: 2, 3: 4, 2: 8}[ln]
		if rw == 2 || rw == 0 && size != 1 || regs[i]%size != 0 {
			return -int64(syscall.EINVAL)
		}
	}
	return 0
}

// loadDebug gives the nucleus DR0-DR3 and DR7 for tr; without a nucleus
// that keeps them (the fake's tests) nothing is armed, and an enabled
// register is EIO, as before W35-S06.
func (tr *Thread) loadDebug(regs [8]uint64) int64 {
	dn, ok := tr.p.sys.nu.(DebugRegser)
	if !ok {
		if regs[drControl]&dr7Enables != 0 {
			return -int64(syscall.EIO)
		}
		return 0
	}
	b := [DebugRegCount]uint64{regs[0], regs[1], regs[2], regs[3], regs[drControl]}
	if err := dn.DebugRegs(tr.nt, &b, true); err != nil {
		return errno(err)
	}
	return 0
}

// clearDebug disarms tr's registers (detach, execve), which must be held.
func (tr *Thread) clearDebug() {
	if tr.debugRegs == ([8]uint64{}) {
		return
	}
	tr.debugRegs = [8]uint64{}
	tr.loadDebug(tr.debugRegs)
}

// debugTrap is the si_code of a #DB whose DR6 the nucleus passed, which is
// kept as the virtual DR6 a tracer reads: a hit, else a single step.
func (tr *Thread) debugTrap(dr6 uint64) int32 {
	tr.debugRegs[drStatus] = dr6 & (dr6Hits | dr6Step)
	if dr6&dr6Hits != 0 {
		return trapHwbkpt
	}
	return trapTrace
}
