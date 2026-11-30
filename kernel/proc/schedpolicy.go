package proc

// schedpolicy.go - sched_setscheduler(2) and sched_setparam(2) (W40-S05:
// Mesa's llvmpipe threads ask for SCHED_IDLE, found by make sdl-census).
// Burrow's nucleus has one policy, weighted fair (cgroup weights, W39-S05),
// so the normal policies (SCHED_OTHER, SCHED_BATCH, SCHED_IDLE) are
// accepted with priority 0 and change nothing, and sched_getscheduler keeps
// saying SCHED_OTHER; the real-time ones are refused with EPERM, as Linux
// refuses them to a process whose RLIMIT_RTPRIO is 0. Never blocks.
// Docs: docs/02-architecture/POSIX_COVERAGE.md (142, 144).

import "syscall"

const (
	schedOther       = 0
	schedFIFO        = 1
	schedRR          = 2
	schedBatch       = 3
	schedIdle        = 5
	schedResetOnFork = 0x40000000
	schedParamBytes  = 4 // struct sched_param: int sched_priority
)

// schedCheck reads param and answers for policy on pid's target.
func (p *Process) schedCheck(pid uint64, policy int64, param uint64) int64 {
	if param == 0 {
		return -int64(syscall.EINVAL)
	}
	if e := p.schedTarget(pid); e < 0 {
		return e
	}
	b := make([]byte, schedParamBytes)
	if err := p.mem.CopyIn(param, b); err != nil {
		return errno(err)
	}
	prio := int32(uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24)
	switch policy &^ schedResetOnFork {
	case schedOther, schedBatch, schedIdle:
		if prio != 0 {
			return -int64(syscall.EINVAL)
		}
		return 0
	case schedFIFO, schedRR:
		if prio < 1 || prio > 99 {
			return -int64(syscall.EINVAL)
		}
		return -int64(syscall.EPERM) // no real-time scheduling
	}
	return -int64(syscall.EINVAL)
}

// sched_setscheduler(pid, policy, param).
func sysSchedSetschedulerFn(p *Process, a [6]uint64) (int64, bool) {
	if int64(a[1]) < 0 {
		return ok(-int64(syscall.EINVAL))
	}
	return ok(p.schedCheck(a[0], int64(a[1]), a[2]))
}

// sched_setparam(pid, param): the policy stays SCHED_OTHER.
func sysSchedSetparamFn(p *Process, a [6]uint64) (int64, bool) {
	return ok(p.schedCheck(a[0], schedOther, a[1]))
}

func init() {
	table[144] = sysSchedSetschedulerFn
	table[142] = sysSchedSetparamFn
}
