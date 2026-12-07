package proc

// mincore.go - mincore(2) (W45-S03): which pages of a mapped range are in
// memory, one byte per page (bit 0). HotSpot asks it how much of a thread's
// stack is committed (os::committed_in_range: -XX:+AlwaysPreTouchStacks,
// NMT) and used to see it unimplemented. A page counts when the address
// space has a frame for it; an untouched page of an area, a file page
// included, does not (Linux would count a file page that is in its page
// cache: Burrow's cache is not asked). EINVAL for an unaligned start, ENOMEM
// for a range that is not mapped throughout, as Linux. The vector goes out
// in pieces, so a huge range costs no huge buffer. Never changes the
// address space.
// Docs: POSIX_COVERAGE.md; docs/04-plan/waves/WAVE-45-java.md (S03).

import "syscall"

const mincoreChunkPages = 1 << 16 // pages answered per copy-out

// mincore(addr, length, vec)
func sysMincoreFn(p *Process, a [6]uint64) (int64, bool) {
	addr, length, vec := a[0], a[1], a[2]
	if addr%PageSize != 0 {
		return ok(-int64(syscall.EINVAL))
	}
	if length == 0 {
		return ok(0)
	}
	end := addr + pageUp(length)
	if end < addr || end > UserTop {
		return ok(-int64(syscall.ENOMEM))
	}
	m := p.mem
	m.mu.Lock()
	covered := m.coveredLocked(addr, end)
	m.mu.Unlock()
	if !covered {
		return ok(-int64(syscall.ENOMEM))
	}
	for lo := addr; lo < end; lo += mincoreChunkPages * PageSize {
		hi := min(end, lo+mincoreChunkPages*PageSize)
		out := make([]byte, (hi-lo)/PageSize)
		m.mu.Lock()
		for _, pg := range m.pagesIn(lo, hi) {
			out[(pg-lo)/PageSize] = 1
		}
		m.mu.Unlock()
		if err := m.CopyOut(vec+(lo-addr)/PageSize, out); err != nil {
			return ok(errno(err))
		}
	}
	return ok(0)
}

func init() {
	table[27] = sysMincoreFn
}
