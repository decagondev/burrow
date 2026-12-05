package proc

// mempolicy.go - get_mempolicy(2) as Linux answers on a machine with one
// memory node (W44-S03): every policy is MPOL_DEFAULT with an empty node
// mask, the allowed nodes are node 0, and any address's page is on node 0.
// .NET's runtime probes NUMA with get_mempolicy(NULL, NULL, 0, 0, 0); a
// failure there is taken as no NUMA too, but Linux says 0. set_mempolicy
// and mbind are not served (no census has seen them). Must never claim a
// second node. Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S03).

import (
	"encoding/binary"
	"syscall"
)

const (
	mpolDefault       = 0
	mpolFNode         = 1 << 0
	mpolFAddr         = 1 << 1
	mpolFMemsAllowed  = 1 << 2
	maxMaskBytes      = 4096 // a larger mask is refused, as Linux's PAGE_SIZE bound
	nodeMaskWordBytes = 8
)

// get_mempolicy(mode, nodemask, maxnode, addr, flags).
func sysGetMempolicyFn(p *Process, a [6]uint64) (int64, bool) {
	modeVA, maskVA, maxnode, addr, flags := a[0], a[1], a[2], a[3], a[4]
	if flags&^(mpolFNode|mpolFAddr|mpolFMemsAllowed) != 0 {
		return ok(-int64(syscall.EINVAL))
	}
	var nodes uint64 // the mask written: none for MPOL_DEFAULT
	mode := uint32(mpolDefault)
	switch {
	case flags&mpolFMemsAllowed != 0:
		if flags&(mpolFNode|mpolFAddr) != 0 {
			return ok(-int64(syscall.EINVAL))
		}
		nodes = 1
	case flags&mpolFAddr != 0:
		if !p.mem.mapped(addr) {
			return ok(-int64(syscall.EFAULT))
		}
		// with MPOL_F_NODE: the node of addr's page, 0; else its policy, the default
	case flags&mpolFNode != 0:
		return ok(-int64(syscall.EINVAL)) // only an interleaving policy has a next node
	case addr != 0:
		return ok(-int64(syscall.EINVAL))
	}
	if modeVA != 0 {
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], mode)
		if p.mem.CopyOut(modeVA, b[:]) != nil {
			return ok(-int64(syscall.EFAULT))
		}
	}
	if maskVA == 0 {
		return ok(0)
	}
	words := (maxnode - 1 + 63) / 64 // Linux copies ALIGN(maxnode-1, 64) bits
	if maxnode < 1 || words*nodeMaskWordBytes > maxMaskBytes {
		return ok(-int64(syscall.EINVAL))
	}
	if words == 0 {
		return ok(0)
	}
	b := make([]byte, words*nodeMaskWordBytes)
	binary.LittleEndian.PutUint64(b, nodes)
	if p.mem.CopyOut(maskVA, b) != nil {
		return ok(-int64(syscall.EFAULT))
	}
	return ok(0)
}

// mapped says whether va is inside an area or a backed page.
func (m *Mem) mapped(va uint64) bool {
	if va >= UserTop {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, backed := m.pages[pageDown(va)]; backed {
		return true
	}
	_, in := m.areaAt(va)
	return in
}

func init() { table[239] = sysGetMempolicyFn }
