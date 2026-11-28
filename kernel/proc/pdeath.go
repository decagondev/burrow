package proc

// pdeath.go - PR_SET_PDEATHSIG and PR_GET_PDEATHSIG (W38-S06): the signal
// a process asks for when its parent exits (svc's services die with svc,
// so the kernel's restart of svc starts them once). Linux ties it to the
// parent thread; Burrow's parents are processes, so the parent's exit
// sends it. A fork's child starts without one; a set-id execve and a
// change of ids clear it, as Linux's commit_creds does. Never sent to a
// child that has exited already.
// Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S06).

import (
	"encoding/binary"
	"syscall"
)

const (
	prSetPdeathsig = 1
	prGetPdeathsig = 2
)

// pdeathPrctl answers prctl's two options; handled is false for others.
func (p *Process) pdeathPrctl(a [6]uint64) (res int64, handled bool) {
	switch a[0] {
	case prSetPdeathsig:
		if a[1] > nSig {
			return -int64(syscall.EINVAL), true
		}
		p.mu.Lock()
		p.pdeathSig = int(a[1])
		p.mu.Unlock()
		return 0, true
	case prGetPdeathsig:
		p.mu.Lock()
		sig := p.pdeathSig
		p.mu.Unlock()
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], uint32(sig))
		return errno(p.mem.CopyOut(a[1], b[:])), true
	}
	return 0, false
}

// pdeathOf is a child's death signal, or 0 (s.mu held: s.mu before p.mu).
func (c *Process) pdeathOf() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.exited {
		return 0
	}
	return c.pdeathSig
}

// sendPdeath sends each orphan its death signal from parent (s.mu not held).
func sendPdeath(orphans []*Process, sigs []int, parent int) {
	for i, c := range orphans {
		c.send(sigs[i], sigInfo{signo: int32(sigs[i]), code: siUser, pid: int32(parent)})
	}
}
