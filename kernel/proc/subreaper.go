package proc

// subreaper.go - PR_SET_CHILD_SUBREAPER and PR_GET_CHILD_SUBREAPER
// (W41-S05): a process that asks adopts its descendants orphaned below
// it instead of its namespace's init, as Linux's find_new_reaper does:
// conmon is one, so the container's init, whose parent (burrow-oci
// create) exits at once, is conmon's to wait for. Not inherited by a
// fork's child. Never crosses a pid namespace: the search stops at the
// orphan's namespace init. Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S05).

import "encoding/binary"

const (
	prSetChildSubreaper = 36
	prGetChildSubreaper = 37
	maxAncestors        = 1 << 16 // a parent chain is never longer: a guard, not a limit
)

// subreaperPrctl answers the two options; handled is false for others.
func (p *Process) subreaperPrctl(a [6]uint64) (res int64, handled bool) {
	switch a[0] {
	case prSetChildSubreaper:
		p.subreaper.Store(a[1] != 0)
		return 0, true
	case prGetChildSubreaper:
		var b [4]byte
		if p.subreaper.Load() {
			binary.LittleEndian.PutUint32(b[:], 1)
		}
		return errno(p.mem.CopyOut(a[1], b[:])), true
	}
	return 0, false
}

// subreaperFor is the nearest living ancestor of p in its pid namespace,
// below the namespace's init, that asked to be a subreaper, or nil (s.mu
// held).
func (p *Process) subreaperFor(nsInit *Process) *Process {
	s, ns := p.sys, p.pidSpace()
	a := s.byPID[p.PPID]
	for i := 0; i < maxAncestors && a != nil && a != nsInit && a != s.init && a.pidSpace() == ns; i++ {
		if a.subreaper.Load() && !a.zombie {
			return a
		}
		a = s.byPID[a.PPID]
	}
	return nil
}

// notifyAdopted sends the reaper SIGCHLD for each zombie it adopted, as
// Linux's reparent_leader does: a subreaper that waits through a signalfd
// (conmon) learns of a child that ended before it was its child. Never
// called with s.mu held.
func notifyAdopted(reaper *Process, zombies []*Process) {
	if reaper == reaper.sys.init {
		return // the kernel's init reaps without signals
	}
	for _, c := range zombies {
		how, status := int32(cldExited), int32(c.exitCode)
		if c.termSig != 0 {
			how, status = int32(c.killedCode()), int32(c.termSig)
		}
		reaper.send(sigCHLD, chldInfo(c, int32(reaper.out(c.PID)), how, status))
	}
}
