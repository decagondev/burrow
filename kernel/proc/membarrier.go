package proc

// membarrier.go - membarrier(2) as Linux 6.x answers it (W44-S03): QUERY
// lists the commands; GLOBAL and GLOBAL_EXPEDITED are a barrier on every
// CPU; PRIVATE_EXPEDITED (and _SYNC_CORE: an interrupt's IRETQ serialises
// the core too) a barrier on every CPU running this address space, through
// nu_as_barrier (Barrierer), after the Mem registered for it, else EPERM;
// GET_REGISTRATIONS the Mem's registrations. A registration belongs to the
// address space: threads and CLONE_VM share it, fork and execve start
// without (a new Mem). RSEQ's commands are not offered: Burrow has no
// rseq. Must never answer before the barrier is done: .NET's GC and
// HotSpot's handshakes rely on it, rarely and only on many CPUs (PIT-189).
// Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S03).

import "syscall"

const (
	mbQuery                   = 0
	mbGlobal                  = 1 << 0
	mbGlobalExpedited         = 1 << 1
	mbRegGlobalExpedited      = 1 << 2
	mbPrivateExpedited        = 1 << 3
	mbRegPrivateExpedited     = 1 << 4
	mbPrivateExpeditedSync    = 1 << 5
	mbRegPrivateExpeditedSync = 1 << 6
	mbGetRegistrations        = 1 << 9

	mbSupported = mbGlobal | mbGlobalExpedited | mbRegGlobalExpedited |
		mbPrivateExpedited | mbRegPrivateExpedited |
		mbPrivateExpeditedSync | mbRegPrivateExpeditedSync | mbGetRegistrations
)

// Barrierer is what a Nucleus may also offer (W44-S03, nu_as_barrier): a
// return only once every CPU running space as (0: every CPU) has passed a
// full barrier.
type Barrierer interface {
	Barrier(as uint64) error
}

// membarrier(cmd, flags, cpu_id).
func sysMembarrierFn(p *Process, a [6]uint64) (int64, bool) {
	cmd, flags := a[0], a[1]
	if flags != 0 {
		return ok(-int64(syscall.EINVAL))
	}
	m := p.mem
	switch cmd {
	case mbQuery:
		return ok(mbSupported)
	case mbGetRegistrations:
		return ok(int64(m.barriers.Load()))
	case mbRegGlobalExpedited, mbRegPrivateExpedited, mbRegPrivateExpeditedSync:
		m.barriers.Or(uint32(cmd))
		return ok(0)
	case mbGlobal, mbGlobalExpedited:
		return ok(p.sys.barrier(0))
	case mbPrivateExpedited, mbPrivateExpeditedSync:
		if m.barriers.Load()&uint32(cmd<<1) == 0 {
			return ok(-int64(syscall.EPERM))
		}
		return ok(p.sys.barrier(m.Space()))
	}
	return ok(-int64(syscall.EINVAL))
}

// barrier runs nu_as_barrier for space as; with one CPU, or a nucleus
// without it (host tests), there is nothing to wait for.
func (s *System) barrier(as uint64) int64 {
	b, has := s.nu.(Barrierer)
	if !has || numCPU() == 1 {
		return 0
	}
	if err := b.Barrier(as); err != nil {
		return errno(err)
	}
	return 0
}
