package proc

// aslimit.go - RLIMIT_AS, ulimit -v (W46-S04): a mapping that would take a
// process's address space past its soft limit is ENOMEM, as Linux's
// may_expand_vm: mmap, brk (which then keeps its old break), mremap's
// growth, shmat. What counts is every area (areas are what Linux's
// total_vm counts: reserved, not backed); a MAP_FIXED mapping counts
// without what it replaces. Device mappings and the vDSO are not areas and
// are not counted. The limit lives on the Mem so reserve can check it
// under the Mem's lock: set by setrlimit and prlimit, kept by fork, taken
// from the process's limits again at execve. execve's own image is not
// checked (Linux refuses an image past the limit; here its first mmap or
// brk is). coreutils' bounded-memory tests run programs under the smallest
// ulimit -v that lets them start. Never sleeps. Docs:
// docs/02-architecture/POSIX_COVERAGE.md.

import "syscall"

const rlimitAS = 9

// setASLimit sets m's limit from a soft RLIMIT_AS. It is kept plus one, so
// that infinity wraps to 0, none, and a limit of 0 is one (BUG-0318).
func (m *Mem) setASLimit(soft uint64) { m.asLimit.Store(soft + 1) }

// overLimitLocked says whether [lo, hi) would take m past its limit
// (m.mu held): the areas outside the range, and the range.
func (m *Mem) overLimitLocked(lo, hi uint64) bool {
	lim := m.asLimit.Load()
	if lim == 0 {
		return false
	}
	total := hi - lo
	for _, a := range m.areas {
		total += a.end - a.start
		if a.end > lo && a.start < hi { // the part the new range replaces
			total -= min(a.end, hi) - max(a.start, lo)
		}
	}
	return total > lim-1
}

// errAS is what a mapping past the limit fails with.
var errAS error = syscall.ENOMEM
