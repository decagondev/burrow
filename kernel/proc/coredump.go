package proc

// coredump.go - core dumps (W44-S05): a process ended by a signal whose
// default action dumps core (SIGQUIT, SIGILL, SIGTRAP, SIGABRT, SIGBUS,
// SIGFPE, SIGSEGV, SIGXCPU, SIGXFSZ, SIGSYS) writes an ELF core file
// before it exits, as Linux's do_coredump: when RLIMIT_CORE allows a page
// (Linux's default soft limit is 0, limits.go), the process is dumpable
// and /proc/sys/kernel/core_pattern names a file (a pipe, "|...", is not
// served: no core). The other threads are interrupted and held unanswered
// while the core is written (the dispatcher drops their requests, quick
// paths decline), so their registers are the ones they stopped with; one
// that never stops within a second is left out. The file is the pattern
// expanded (corepattern.go) from the process's cwd, created 0600 as the
// process, never through a final link, never over a file the process does
// not own; a write past RLIMIT_CORE or a full disk ends the core where it
// is, never the kernel (PIT-191). The wait status then carries WCOREDUMP
// and SIGCHLD CLD_DUMPED. Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S05).

import "time"

const (
	sigXCPU      = 24
	rlimitCore   = 4
	coreHoldWait = time.Second // the longest a thread is waited for
	coreSignals  = 1<<(sigQUIT-1) | 1<<(sigILL-1) | 1<<(sigTRAP-1) | 1<<(sigABRT-1) | 1<<(sigBUS-1) |
		1<<(sigFPE-1) | 1<<(sigSEGV-1) | 1<<(sigXCPU-1) | 1<<(sigXFSZ-1) | 1<<(sigSYS-1)
)

// dyingThread is the thread whose signal ends the process, and its siginfo.
type dyingThread struct {
	tid  int
	info sigInfo
}

func coreSignal(sig int) bool { return sig >= 1 && sig <= nSig && coreSignals&bit(sig) != 0 }

// dieOf records t and info as what ends p, then ends it with sig.
func (t *Thread) dieOf(sig int, info sigInfo, reason string) {
	t.p.mu.Lock()
	if t.p.dying.tid == 0 {
		t.p.dying = dyingThread{tid: t.TID, info: info}
	}
	t.p.mu.Unlock()
	t.p.exit(0, sig, reason)
}

// killedCode is SIGCHLD's and waitid's code for a process a signal ended.
func (p *Process) killedCode() int {
	if p.cored {
		return cldDumped
	}
	return cldKilled
}

// dumpFirst writes a core when sig asks for one; an exit while another
// thread writes one waits for it, so memory stays until it is written.
func (p *Process) dumpFirst(sig int) {
	p.mu.Lock()
	switch {
	case p.exited:
		p.mu.Unlock()
		return
	case p.dumpDone != nil:
		ch := p.dumpDone
		p.mu.Unlock()
		<-ch
		return
	case !coreSignal(sig):
		p.mu.Unlock()
		return
	}
	p.dumpDone = make(chan struct{})
	dying := p.dying
	soft, _ := p.limits(rlimitCore)
	undumpable := p.undumpable
	p.mu.Unlock()
	defer close(p.dumpDone)
	pattern := p.sys.CorePattern()
	if soft < PageSize || undumpable || pattern == "" || pattern[0] == '|' {
		return
	}
	p.dumping.Store(true)
	p.mem.askForTouches(true) // W55-S02: and asking, they are held
	name, err := p.writeCore(sig, dying, pattern, soft)
	if err != nil {
		p.sys.log.Warnf("pid %d: no core: %v", p.PID, err)
		return
	}
	p.cored = true
	p.sys.log.Infof("pid %d: core written to %s", p.PID, name)
}

// writeCore writes the core file and says its name.
func (p *Process) writeCore(sig int, dying dyingThread, pattern string, limit uint64) (string, error) {
	threads := p.coreThreads(dying.tid)
	cp := p.coreProc(sig, dying)
	p.mu.Lock()
	brkStart := p.brkStart
	p.mu.Unlock()
	name := p.coreName(pattern, sig, dying.tid)
	f, err := p.openCore(name)
	if err != nil {
		return name, err
	}
	w := coreWriter{f: f, limit: limit}
	total := assembleCore(&w, p.mem, &cp, threads, p.CoreFilter(), p.Path, brkStart)
	if w.err == nil {
		w.err = f.Truncate(int64(min(total, limit))) // holes up to the end
	}
	if err := f.Close(); w.err == nil {
		w.err = err
	}
	return name, w.err
}

// assembleCore writes the core of m, cp and threads through w and says
// its whole size; pages never touched are left as holes.
func assembleCore(w *coreWriter, m *Mem, cp *coreProc, threads []coreThread, filter uint32, exe string, brkStart uint64) uint64 {
	segs, files := m.coreSegments(filter, exe, brkStart)
	cp.files = files
	notes := coreNotes(cp, threads)
	head, offs := coreHeader(len(notes), segs)
	w.at(0, head)
	w.at(uint64(len(head)), notes)
	total := pageUp(uint64(len(head) + len(notes)))
	buf := make([]byte, PageSize)
	for i, s := range segs {
		for va := s.start; va < s.start+s.fileBytes && w.err == nil; va += PageSize {
			if m.corePage(va, buf) && !allZero(buf) {
				w.at(offs[i]+va-s.start, buf)
			}
		}
		total = offs[i] + s.fileBytes
	}
	return total
}

// coreWriter writes at offsets below limit; the first error stops it.
type coreWriter struct {
	f interface {
		WriteAt([]byte, int64) (int, error)
	}
	limit uint64
	err   error
}

func (w *coreWriter) at(off uint64, b []byte) {
	if w.err != nil || off >= w.limit {
		return
	}
	b = b[:min(uint64(len(b)), w.limit-off)]
	_, w.err = w.f.WriteAt(b, int64(off))
}

func allZero(b []byte) bool {
	for _, c := range b {
		if c != 0 {
			return false
		}
	}
	return true
}

// coreThreads interrupts p's other threads and reads every thread's
// registers once it is held; the dying thread first.
func (p *Process) coreThreads(dyingTID int) []coreThread {
	s := p.sys
	p.mu.Lock()
	var list []*Thread
	for _, t := range p.threads {
		if !t.exited {
			list = append(list, t)
		}
	}
	p.mu.Unlock()
	sortThreads(list, dyingTID)
	for _, t := range list[min(1, len(list)):] {
		s.nu.Interrupt(t.nt)
	}
	out := make([]coreThread, len(list))
	got := make([]bool, len(list))
	for deadline := time.Now().Add(coreHoldWait); ; time.Sleep(time.Millisecond) {
		left := 0
		for i, t := range list {
			if !got[i] {
				got[i] = s.nu.Regs(t.nt, &out[i].regs, false) == nil
			}
			if !got[i] {
				left++
			}
		}
		if left == 0 || time.Now().After(deadline) {
			break
		}
	}
	var kept []coreThread
	for i, t := range list {
		if !got[i] {
			s.log.Warnf("pid %d tid %d: not in the core: it never stopped", p.PID, t.TID)
			continue
		}
		c := out[i]
		c.tid, c.orig = p.out(t.TID), -1
		p.mu.Lock()
		c.sigPend, c.sigHold = t.pending|p.pending, t.sigMask
		p.mu.Unlock()
		c.utime, c.stime, _ = s.nu.ThreadTimes(t.nt)
		kept = append(kept, c)
	}
	return kept
}

// sortThreads orders threads by TID with dyingTID's first.
func sortThreads(list []*Thread, dyingTID int) {
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && threadBefore(list[j], list[j-1], dyingTID); j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
}

func threadBefore(a, b *Thread, dyingTID int) bool {
	if a.TID == dyingTID || b.TID == dyingTID {
		return a.TID == dyingTID
	}
	return a.TID < b.TID
}

// coreProc is the process-wide notes' contents.
func (p *Process) coreProc(sig int, dying dyingThread) coreProc {
	c := p.Cred()
	info := dying.info
	if info.signo != int32(sig) {
		info = sigInfo{signo: int32(sig), code: siKernel}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	name := comm(p.Path)
	if p.main != nil {
		name = p.main.nameLocked()
	}
	return coreProc{pid: p.out(p.PID), ppid: p.out(p.PPID), pgrp: p.out(p.PGID), sid: p.out(p.SID),
		uid: c.UID[idReal], gid: c.GID[idReal], comm: name, args: psargs(p.argv), sig: sig,
		info: info, auxv: p.mem.auxv}
}
