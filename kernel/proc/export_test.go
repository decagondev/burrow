// export_test.go - hooks the external tests (package proc_test) need into
// package proc's internals. Test builds only; never part of the kernel.
package proc

// SetNumCPU makes the affinity calls see n CPUs online (W20-S08) and
// returns a function that restores the real count.
func SetNumCPU(n int) (restore func()) {
	saved := numCPU
	numCPU = func() int { return n }
	return func() { numCPU = saved }
}

// LockMem holds m's lock until the returned function is called (W36-S02:
// a first touch on the dispatcher must decline a busy lock, not wait).
func LockMem(m *Mem) (unlock func()) {
	m.mu.Lock()
	return m.mu.Unlock
}

// QuickFill is Mem.quickFill (W36-S02).
func (m *Mem) QuickFill(va uint64, write bool) bool { return m.quickFill(va, write) }

// PickAddr runs mmap's choice of address (W40-S08, mmaphint.go) for a
// process whose memory is m and whose next free address is mmapBase.
func PickAddr(m *Mem, addr, n, flags uint64) (uint64, int64) {
	p := &Process{mem: m, mmapNext: mmapBase}
	return p.pickAddrFlags(addr, n, flags)
}

// ExitRobust walks a robust list at head in m as a dying thread tid's
// (W41-S10, robustexit.go).
func ExitRobust(m *Mem, head uint64, tid int) {
	p := &Process{sys: &System{}, mem: m}
	t := &Thread{p: p, robustList: head}
	t.exitRobust(m, tid)
}

// FaultFrame reports fault request r for a thread of a process on m and
// writes its signal frame below sp (W44-S01): the signal, the siginfo and
// the sigcontext a handler reads.
func FaultFrame(m *Mem, r Request, bus bool, sp uint64) (sig int, si, sc []byte, err error) {
	p := &Process{mem: m}
	t := &Thread{p: p}
	sig, info := t.faultReport(r, bus)
	h, err := p.pushFrame(Regs{RSP: sp}, sig, sigaction{handler: 0x1000, flags: saSiginfo}, 0, info, altStack{})
	if err != nil {
		return sig, nil, nil, err
	}
	si, sc = make([]byte, 128), make([]byte, 256)
	if err := m.CopyIn(h.RSI, si); err != nil {
		return sig, nil, nil, err
	}
	return sig, si, sc, m.CopyIn(h.RDX+ucMcontext, sc)
}

// SegvCode is SIGSEGV's si_code for a page fault at va (W44-S01).
func SegvCode(m *Mem, va uint64) int32 { return m.segvCode(va) }

// ProcessOf is the live process with global pid (W44-S03: a fork's child).
func ProcessOf(s *System, pid int) *Process {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.byPID[pid]
}
