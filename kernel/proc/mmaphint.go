// mmaphint.go - where mmap puts a mapping without MAP_FIXED (W40-S08), as
// Linux does: an address the caller suggests is used when the range is free
// (Amiberry reserves the Amiga's memory below 4 GiB with hints, its JIT
// needs it there), MAP_FIXED_NOREPLACE is that address or EEXIST, and
// MAP_32BIT looks for room in [1 GiB, 2 GiB). Otherwise the next range
// above mmapNext that nothing overlaps. Never replaces what is mapped
// unless MAP_FIXED says so. Docs: docs/02-architecture/POSIX_COVERAGE.md
// (mmap), WAVE-40-sdl-emulators.md (S08).
package proc

import (
	"sort"
	"syscall"
)

const (
	map32Bit          = 0x40
	mapFixedNoReplace = 0x100000
	mmapMinAddr       = 0x10000     // Linux's vm.mmap_min_addr
	map32Lo           = 0x4000_0000 // MAP_32BIT's window, as x86-64 Linux's
	map32Hi           = 0x8000_0000
)

// busyEnd reports whether anything is mapped in [va, va+n) and, if so, the
// end of the first thing found there (m.mu not held).
func (m *Mem) busyEnd(va, n uint64) (uint64, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := sort.Search(len(m.areas), func(i int) bool { return m.areas[i].end > va })
	if i < len(m.areas) && m.areas[i].start < va+n {
		return m.areas[i].end, true
	}
	if n/PageSize <= uint64(len(m.pages)) {
		for p := va; p < va+n; p += PageSize {
			if _, ok := m.pages[p]; ok {
				return p + PageSize, true
			}
		}
		return 0, false
	}
	low, busy := uint64(0), false
	for p := range m.pages { // pages mapped without an area (devices)
		if p >= va && p < va+n && (!busy || p < low) {
			low, busy = p, true
		}
	}
	return low + PageSize, busy
}

// findFree is the lowest free range of n bytes in [lo, hi), from lo up.
func (m *Mem) findFree(lo, hi, n uint64) (uint64, bool) {
	for va := lo; va >= lo && va+n <= hi; {
		end, busy := m.busyEnd(va, n)
		if !busy {
			return va, true
		}
		if va = pageUp(end); lo != map32Lo {
			va += PageSize // a guard page
		}
	}
	return 0, false
}

// pickAddrFlags is pickAddr with mmap's flags: MAP_FIXED replaces, a hint
// is taken when free, MAP_FIXED_NOREPLACE refuses a busy one, MAP_32BIT
// stays below 2 GiB (mem.placing held, p.mu not).
func (p *Process) pickAddrFlags(addr, n, flags uint64) (uint64, int64) {
	if flags&mapFixed != 0 {
		return p.pickAddr(addr, n, true)
	}
	hint := pageUp(addr)
	if addr != 0 && hint >= mmapMinAddr && hint < UserTop && n <= UserTop-hint &&
		(flags&map32Bit == 0 || hint+n <= map32Hi) {
		if _, busy := p.mem.busyEnd(hint, n); !busy {
			return hint, 0
		}
	}
	switch {
	case flags&mapFixedNoReplace != 0:
		if addr%PageSize != 0 || addr == 0 {
			return 0, -int64(syscall.EINVAL)
		}
		return 0, -int64(syscall.EEXIST)
	case flags&map32Bit != 0:
		if va, found := p.mem.findFree(map32Lo, map32Hi, n); found {
			return va, 0
		}
		return 0, -int64(syscall.ENOMEM)
	}
	return p.pickAddr(0, n, false)
}
