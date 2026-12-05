package proc

// ptracewait.go - what a tracer's waits see (W35-S02): each ptrace stop of
// a tracee, once, whether or not the tracee is its child and whatever
// WUNTRACED says, with the tracee's TID and status sig<<8|0x7F; and the
// exit of a tracee that is not its child (a child's exit is reaped by the
// parent's own wait, which also ends the tracing), and since W35-S03 the
// exit of each traced thread but the leader. The tracee's parent never
// sees its ptrace stops. Must never: report a stop twice, or reap a
// process for a tracer that is not its parent. Docs: WAVE-35-debugging.md
// (S02), PIT-147.

import "sort"

// traceeReadyLocked finds a tracee of p that match accepts with a stop or
// an exit to report (s.mu held), forgotten unless keep; any says whether
// match accepted one at all.
func (p *Process) traceeReadyLocked(match func(c *Process, id int) bool, keep bool) (w waited, any bool) {
	tids := make([]int, 0, len(p.tracees))
	for tid := range p.tracees {
		tids = append(tids, tid)
	}
	sort.Ints(tids)
	for _, tid := range tids {
		tr := p.tracees[tid]
		if !match(tr.p, tid) {
			continue
		}
		any = true
		switch {
		case tr.traceNote != 0:
			w = waited{c: tr.p, code: cldTrapped, tid: tid, note: tr.traceNote, sig: tr.traceNote >> 8 & 0xFF}
			if !keep {
				tr.traceNote = 0
			}
			return w, true
		case tr.traceGone && (tid != tr.p.PID || tr.p.PPID != p.PID):
			w = waited{c: tr.p, code: cldExited, tid: tid}
			switch {
			case tid != tr.p.PID: // W35-S03: a thread, not the process: its own report
				w.threadExit, w.note = true, int(tr.p.waitStatus())
				if tr.traceExit&exitedAlone != 0 {
					w.note = tr.traceExit &^ exitedAlone
				}
			case tr.p.termSig != 0:
				w.code, w.sig = tr.p.killedCode(), tr.p.termSig
			}
			if !keep {
				delete(p.tracees, tid)
				tr.tracer = nil
			}
			return w, true
		}
	}
	return waited{}, any
}

// dropTraceeLocked ends p's tracing of c's threads: p reaped c (s.mu held).
func (p *Process) dropTraceeLocked(c *Process) {
	for tid, tr := range p.tracees {
		if tr.p == c {
			delete(p.tracees, tid)
			tr.tracer = nil
		}
	}
}

// endTracedLocked tells the tracers of threads, p's as it exits, that they
// are gone (s.mu held), and returns those tracers.
func (p *Process) endTracedLocked(threads []*Thread) []*Process {
	var tracers []*Process
	for _, t := range threads {
		if t.tracer == nil {
			continue
		}
		t.traceGone, t.traceNote = true, 0
		t.tracer.childExited()
		tracers = append(tracers, t.tracer)
	}
	return tracers
}
