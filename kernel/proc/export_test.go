// export_test.go - hooks the external tests (package proc_test) need into
// package proc's internals. Test builds only; never part of the kernel.
package proc

import (
	"io/fs"

	"burrow/kernel/fsattr"
)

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
	h, err := p.pushFrame(Regs{RSP: sp}, sig, sigaction{handler: 0x1000, flags: saSiginfo}, 0, info, altStack{}, nil)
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

// CoreImage is the core file coredump.go writes for a process on m with a
// thread of each tid stopped at rip, ended by SIGSEGV, cut at limit
// (W44-S05).
func CoreImage(m *Mem, filter uint32, tids []int, rips []uint64, limit uint64) []byte {
	var buf memWriterAt
	cp := coreProc{pid: tids[0], ppid: 1, pgrp: tids[0], sid: tids[0], comm: "coretest", args: "coretest segv",
		sig: sigSEGV, info: sigInfo{signo: sigSEGV, code: 1, addr: 0x10}, auxv: []uint64{6, PageSize, 0, 0}}
	var threads []coreThread
	for i, tid := range tids {
		threads = append(threads, coreThread{tid: tid, orig: -1, regs: Regs{RIP: rips[i], RSP: 0x7000}})
	}
	w := coreWriter{f: &buf, limit: limit}
	total := assembleCore(&w, m, &cp, threads, filter, "/bin/coretest", 0)
	if n := int(min(total, limit)); len(buf.b) < n {
		buf.b = append(buf.b, make([]byte, n-len(buf.b))...)
	}
	return buf.b
}

// ExpandCore is core_pattern's expansion (W44-S05, corepattern.go).
func ExpandCore(pattern string, vals map[byte]string) string { return expandCore(pattern, vals) }

// SetNoDump marks [va, va+n) MADV_DONTDUMP (W44-S05).
func SetNoDump(m *Mem, va, n uint64) { m.adviseAreas(va, va+n, func(a *area) { a.noDump = true }) }

type memWriterAt struct{ b []byte }

func (w *memWriterAt) WriteAt(p []byte, off int64) (int, error) {
	if end := int(off) + len(p); end > len(w.b) {
		w.b = append(w.b, make([]byte, end-len(w.b))...)
	}
	return copy(w.b[off:], p), nil
}

// OpenWritable is an open of name for writing whose lookup found it, or
// did not (exists), before the open: a stale "not there" (BUG-0172).
func OpenWritable(p *Process, name string, exists bool, flags int) (fs.File, error) {
	f, err := p.writable(name, exists, flags, fsattr.New{Mode: 0o644})
	if err == errMadeMeanwhile { // as openName does
		return p.writable(name, true, flags, fsattr.New{Mode: 0o644})
	}
	return f, err
}

// FireTimer runs timer id's expiry now, as its clock would (BUG-0193).
func (p *Process) FireTimer(id int32) {
	p.mu.Lock()
	pt := p.ptimers[id]
	gen := pt.gen
	p.mu.Unlock()
	p.timerFire(pt, gen)
}

// SetAfterWaitScan sets waitChild's hook between a scan that found nothing
// and the wait (BUG-0258) and returns a function that clears it.
func SetAfterWaitScan(f func(t *Thread)) (restore func()) {
	afterWaitScan = f
	return func() { afterWaitScan = nil }
}

// SignalWoken says whether a signal has interrupted t's blocking calls.
func SignalWoken(t *Thread) bool {
	select {
	case <-t.cancel():
		return true
	default:
		return false
	}
}

// CodeAt is Mem.codeAt (W53-S06).
func CodeAt(m *Mem, va uint64) string { return m.codeAt(va) }

// MmapAnon is mmap of private anonymous memory at a hint, for a process
// whose memory is m, callable from many goroutines (BUG-0264).
func MmapAnon(m *Mem) func(hint, n uint64) int64 {
	p := &Process{mem: m, mmapNext: mmapBase}
	return func(hint, n uint64) int64 {
		va, _ := sysMmapFn(p, [6]uint64{hint, n, protWrite, mapPrivate | mapAnon})
		return va
	}
}

// WokenForNothing leaves p's main thread as a signal does that another
// thread took first: its blocking call ends, nothing is pending (BUG-0283).
func (p *Process) WokenForNothing() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.main.wakeLocked()
}

// StopOnly puts p in a group stop that no thread has seen yet.
func (p *Process) StopOnly() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stopped, p.contCh, p.stopSig = true, make(chan struct{}), sigSTOP
}

// ByPID is process pid, a fork's child for instance.
func (s *System) ByPID(pid int) *Process {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.byPID[pid]
}

// Resident is resident's answer and the one usage gets page by page (BUG-0341).
func (m *Mem) Resident() (quick, walked uint64) {
	_, walked = m.usage()
	return m.resident(), walked
}
