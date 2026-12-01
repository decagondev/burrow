package proc

// closerange.go - close_range(2) (W41-S01: aardvark-dns closes everything
// it inherited above stderr; podman's helpers and runtimes do the same).
// Closes, or with CLOSE_RANGE_CLOEXEC marks close-on-exec, every open
// descriptor from first to last. CLOSE_RANGE_UNSHARE is accepted with
// nothing to do: a process's table is shared only by its own threads
// (clone.go wants CLONE_FILES with CLONE_THREAD), never with another
// process. Never touches a descriptor outside the range.
// Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S01), POSIX_COVERAGE.md.

import "syscall"

const (
	closeRangeUnshare = 1 << 1
	closeRangeCloexec = 1 << 2
)

// closeRange drops (or marks) every descriptor in [first, last].
func (t *fdTable) closeRange(first, last uint64, cloexec bool) {
	t.mu.Lock()
	var drop []*file
	for n, e := range t.fds {
		if uint64(n) < first || uint64(n) > last {
			continue
		}
		if cloexec {
			e.cloexec = true
			t.fds[n] = e
			continue
		}
		drop = append(drop, e.file)
		delete(t.fds, n)
	}
	t.mu.Unlock()
	for _, f := range drop {
		t.dropped(f)
		f.unref()
	}
}

// close_range(first, last, flags).
func sysCloseRangeFn(p *Process, a [6]uint64) (int64, bool) {
	first, last, flags := uint64(uint32(a[0])), uint64(uint32(a[1])), a[2]
	if flags&^(closeRangeUnshare|closeRangeCloexec) != 0 || first > last {
		return ok(-int64(syscall.EINVAL))
	}
	p.fds.closeRange(first, last, flags&closeRangeCloexec != 0)
	return ok(0)
}

func init() { table[436] = sysCloseRangeFn }
