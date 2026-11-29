package proc

// procview.go - /proc as a pid namespace sees it (W39-S03): a proc mount
// made inside a pid namespace lists only its processes, by their numbers
// there (pid, parent, group, session, foreground group, threads), and
// "self" is the reader's number there; /proc/<pid>/status says NStgid,
// NSpid, NSpgid and NSsid from the mount's namespace down. The first
// namespace's view is the System itself. Docs: docs/04-plan/waves/WAVE-39-jails.md.

import (
	"io/fs"
	"sort"

	"burrow/kernel/procfs"
	"burrow/kernel/vfs"
)

// pidView is the process table seen from ns.
type pidView struct {
	*System
	ns *pidNS
}

// ProcSource is /proc's source for a proc mount made by p: the System for
// the first pid namespace, else a view of p's.
func (p *Process) ProcSource() procfs.Source {
	if p.pidSpace().level == 0 {
		return p.sys
	}
	return pidView{p.sys, p.pidSpace()}
}

// Pids are the processes visible in the namespace, by their numbers there.
func (v pidView) Pids() []int {
	var out []int
	for _, g := range v.System.Pids() {
		if n := v.ns.local(g); n > 0 {
			out = append(out, n)
		}
	}
	sort.Ints(out)
	return out
}

// Process is pid (the namespace's number) with every number its own.
func (v pidView) Process(pid int) (procfs.Proc, bool) {
	g := v.ns.global(pid)
	if g == 0 {
		return procfs.Proc{}, false
	}
	pr, ok := v.System.processSeen(g, v.ns)
	return pr, ok
}

// MayTrace takes the namespace's number.
func (v pidView) MayTrace(c vfs.Caller, pid int) bool { return v.System.MayTrace(c, v.ns.global(pid)) }

// Local is the reader as the namespace names it (procfs's self).
func (v pidView) Local(c vfs.Caller) int { return v.ns.local(c.PID) }

// processSeen is Process(g) with its numbers as ns names them.
func (s *System) processSeen(g int, ns *pidNS) (procfs.Proc, bool) {
	pr, ok := s.Process(g)
	if !ok {
		return pr, false
	}
	pr.PID, pr.PPID, pr.PGID, pr.SID = ns.local(pr.PID), ns.local(pr.PPID), ns.local(pr.PGID), ns.local(pr.SID)
	if pr.TPGID > 0 {
		pr.TPGID = ns.local(pr.TPGID)
	}
	if pr.TGID != 0 {
		pr.TGID = ns.local(pr.TGID)
	}
	for i := range pr.Tasks {
		pr.Tasks[i].TID = ns.local(pr.Tasks[i].TID)
	}
	s.mu.Lock()
	q := s.byPID[g]
	s.mu.Unlock()
	if q != nil {
		pr.NSpid, pr.NSpgid, pr.NSsid = q.chain(ns, g), q.chain(ns, q.PGID), q.chain(ns, q.SID)
	}
	return pr, true
}

// chain is global's numbers from view down to p's own namespace (NSpid).
func (p *Process) chain(view *pidNS, global int) []int {
	var out []int
	for n := p.pidSpace(); n != nil; n = n.parent {
		out = append([]int{n.local(global)}, out...)
		if n == view || n.level == 0 {
			break
		}
	}
	return out
}

// procPID is the global number of pid n in a /proc path (name, link-free):
// numbered by the pid namespace of the procfs mount that holds it.
func (p *Process) procPID(name string, n int) int {
	f, isF := p.files().(interface{ FSOf(string) fs.FS })
	if !isF {
		return n
	}
	if src, isS := f.FSOf(name).(interface{ Source() procfs.Source }); isS {
		if v, isV := src.Source().(pidView); isV {
			return v.ns.global(n)
		}
	}
	return n
}
