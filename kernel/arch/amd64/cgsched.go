//go:build burrow

package amd64

// cgsched.go - the cpu cgroups' nucleus calls (W39-S05, NUCLEUS_ABI
// 0x1033-0x1036; nucleus/cgcalls.c): a group's weight and quota, a user
// thread's group, a group's end, cpu.stat's counts. Docs: WAVE-39-jails.md.

import (
	"unsafe"

	"burrow/kernel/proc"
)

const (
	nrCgroupSet     = 0x1033
	nrCgroupMove    = 0x1034
	nrCgroupDestroy = 0x1035
	nrCgroupStat    = 0x1036
)

var _ proc.CgroupScheduler = Nucleus{}

// CgroupSet makes or changes nucleus group id.
func (Nucleus) CgroupSet(id uint32, weight int, quotaNS, periodNS int64) error {
	_, err := raw(nrCgroupSet, uintptr(id), uintptr(weight), uintptr(quotaNS), uintptr(periodNS))
	return err
}

// CgroupMove puts user thread nt in group id (0: none).
func (Nucleus) CgroupMove(nt uint64, id uint32) error {
	_, err := raw(nrCgroupMove, uintptr(nt), uintptr(id))
	return err
}

// CgroupDestroy ends group id.
func (Nucleus) CgroupDestroy(id uint32) error {
	_, err := raw(nrCgroupDestroy, uintptr(id))
	return err
}

// CgroupStat is group id's usage, periods, throttled periods and throttled time (ns).
func (Nucleus) CgroupStat(id uint32) ([4]uint64, error) {
	var b [4]uint64
	_, err := raw(nrCgroupStat, uintptr(id), uintptr(unsafe.Pointer(&b[0])))
	return b, err
}
