package proc

// clone3.go - clone3(2) (W39-S03): struct clone_args (flags, pidfd,
// child_tid, parent_tid, exit_signal, stack, stack_size, tls; set_tid and
// cgroup from size 80 and 88), read as Linux does (at least
// CLONE_ARGS_SIZE_VER0, at most a page, any bytes past what Burrow knows
// zero, else E2BIG), handed to clone's body with the stack's top as the
// new stack. set_tid (choosing the child's numbers) and CLONE_INTO_CGROUP
// (S04) are EINVAL for now; CLONE_PIDFD's descriptor goes to pidfd, so it
// may come with CLONE_PARENT_SETTID here. Docs: docs/04-plan/waves/WAVE-39-jails.md.

import (
	"encoding/binary"
	"syscall"
)

const (
	cloneArgsVer0   = 64
	cloneArgsKnown  = 88 // up to cgroup (VER2)
	cloneArgsMax    = 4096
	cloneIntoCgroup = 1 << 33
	sysClone3       = 435
)

func sysClone3Fn(t *Thread, a [6]uint64) (int64, bool) {
	va, size := a[0], a[1]
	switch {
	case size < cloneArgsVer0:
		return ok(-int64(syscall.EINVAL))
	case size > cloneArgsMax:
		return ok(-int64(syscall.E2BIG))
	}
	b := make([]byte, size)
	if err := t.p.mem.CopyIn(va, b); err != nil {
		return ok(-int64(syscall.EFAULT))
	}
	for _, x := range b[min(size, cloneArgsKnown):] {
		if x != 0 {
			return ok(-int64(syscall.E2BIG))
		}
	}
	w := func(i int) uint64 {
		if uint64(8*i+8) > size {
			return 0
		}
		return binary.LittleEndian.Uint64(b[8*i:])
	}
	flags, pidfd, childTID, parentTID, exitSig := w(0), w(1), w(2), w(3), w(4)
	stack, stackSize, tls, setTIDSize, cgroup := w(5), w(6), w(7), w(9), w(10)
	switch {
	case exitSig > nSig || flags&0xFF != 0, // the signal is its own field here
		setTIDSize != 0, flags&cloneIntoCgroup != 0 || cgroup != 0,
		flags>>32 != 0, // CLONE_CLEAR_SIGHAND and CLONE_INTO_CGROUP: not yet
		(stack == 0) != (stackSize == 0):
		return ok(-int64(syscall.EINVAL))
	case flags&clonePidfd != 0 && flags&cloneThread != 0:
		return ok(-int64(syscall.EINVAL))
	}
	if stack != 0 {
		stack += stackSize // the top: x86-64 stacks grow down
	}
	passed := flags
	if flags&cloneThread == 0 {
		passed &^= cloneParentSettid // clone's fork shape keeps its pidfd at parent_tid; written below
	}
	r := t.clone(passed|exitSig, stack, parentTID, childTID, tls, pidfd, sysClone3)
	if r > 0 && flags&cloneParentSettid != 0 && flags&cloneThread == 0 { // clone's fork shape ignores it
		var word [4]byte
		binary.LittleEndian.PutUint32(word[:], uint32(r))
		t.p.mem.CopyOut(parentTID, word[:])
	}
	return ok(r)
}

func init() { ttable[sysClone3] = sysClone3Fn }
