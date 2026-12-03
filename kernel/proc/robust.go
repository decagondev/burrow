package proc

// robust.go - set_robust_list(2) (W24-S02: musl's fork calls it in the
// child, so every forked C program does; dropbear's census showed it). The
// head is recorded per thread and its length checked as Linux does; since
// W41-S10 the list is walked when the thread dies (robustexit.go), so a
// robust mutex its owner held at its death is marked FUTEX_OWNER_DIED. W41-S01:
// get_robust_list too (musl asks it whether robust mutexes are supported
// before making one: podman's shared lock manager); another thread's head
// only for a caller that may trace it.
// Docs: docs/02-architecture/POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"syscall"
)

const robustListHeadBytes = 24 // struct robust_list_head: list, futex_offset, list_op_pending

// set_robust_list(head, len).
func sysSetRobustListFn(t *Thread, a [6]uint64) (int64, bool) {
	if a[1] != robustListHeadBytes {
		return ok(-int64(syscall.EINVAL))
	}
	t.p.mu.Lock()
	t.robustList = a[0]
	t.p.mu.Unlock()
	return ok(0)
}

// get_robust_list(pid, head_ptr, len_ptr): the head a thread (0: the
// caller) registered, and the head's length.
func sysGetRobustListFn(t *Thread, a [6]uint64) (int64, bool) {
	target := t
	if tid := int(int32(a[0])); tid != 0 {
		if tid = t.p.in(tid); tid == 0 {
			return ok(-int64(syscall.ESRCH))
		}
		if target = t.p.sys.thread(-1, tid); target == nil {
			return ok(-int64(syscall.ESRCH))
		}
		if target.p != t.p && !t.p.sys.MayTrace(t.p.caller(), target.p.PID) {
			return ok(-int64(syscall.EPERM))
		}
	}
	target.p.mu.Lock()
	head := target.robustList
	target.p.mu.Unlock()
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], head)
	if err := t.p.mem.CopyOut(a[1], b[:]); err != nil {
		return ok(errno(err))
	}
	binary.LittleEndian.PutUint64(b[:], robustListHeadBytes)
	return ok(errno(t.p.mem.CopyOut(a[2], b[:])))
}

func init() {
	ttable[273] = sysSetRobustListFn
	ttable[274] = sysGetRobustListFn
}
