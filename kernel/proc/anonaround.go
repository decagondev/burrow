package proc

// anonaround.go - fault-around for anonymous memory (W36-S02, BUG-0104):
// a first touch next to a page already backed fills a window of zeroed
// pages at once, mapped in one MapBatch, so a buffer written from one end
// pays a fault per window, not per page. Only sequential use is followed:
// the window opens only when the page below the fault is backed (it then
// runs upward) or the page above is (downward, a stack growing). A first
// touch with neither neighbour, a sparse or random toucher, still fills one
// page, so memory nobody touches is never backed beyond one window past
// what a program walked through (PIT in WAVE-36: fault-around costs
// memory). Only the faulting page must get a frame; the window stops at the
// first page already backed, at the area's end, or where frames run out.
// Docs: docs/04-plan/waves/WAVE-36-bare-metal-speed.md.

// anonAroundPages is the window a sequential first touch fills.
const anonAroundPages = 16

// plainAnon says whether a is anonymous memory that fills with zeros: no
// file, no shared object, not a program's segment, not PROT_NONE.
func (a area) plainAnon() bool {
	return !a.none && a.file == nil && a.shm == nil && !a.program
}

// fillAnonLocked fills p, which is in the plain anonymous area a and not
// backed, and, when its neighbour says the use is sequential, the rest of
// its window. nucleus/quickfill.c follows the same rule.
func (m *Mem) fillAnonLocked(p uint64, a area) error {
	m.quickAllowLocked(a) // W55-S02: the area's next touches need not ask
	lo, hi := m.anonWindowLocked(p, a)
	if hi-lo == PageSize {
		_, err := m.fillLocked(p, a)
		return err
	}
	entries := make([]MapEntry, 0, anonAroundPages)
	for q := lo; q < hi; q += PageSize {
		pa, err := m.nu.PageAlloc()
		if err != nil {
			if len(entries) == 0 || !containsPage(entries, p) {
				m.freeEntries(entries)
				return err // the faulting page itself has no frame
			}
			break
		}
		entries = append(entries, MapEntry{VA: q, PA: pa, Prot: uint64(a.prot)})
	}
	if err := m.mapEntriesLocked(entries); err != nil {
		m.freeEntries(entries)
		return err
	}
	for _, e := range entries {
		m.pages[e.VA] = page{pa: e.PA, prot: a.prot}
	}
	return nil
}

// anonWindowLocked is the run of pages p's fault fills: p alone, or up to
// anonAroundPages from p away from its backed neighbour, inside a and
// stopping before a backed page.
func (m *Mem) anonWindowLocked(p uint64, a area) (lo, hi uint64) {
	_, below := m.pages[p-PageSize]
	_, above := m.pages[p+PageSize]
	switch {
	case below && p > a.start:
		hi = p + PageSize
		for hi < a.end && hi < p+anonAroundPages*PageSize {
			if _, backed := m.pages[hi]; backed {
				break
			}
			hi += PageSize
		}
		return p, hi
	case above && p+PageSize < a.end:
		lo = p
		for lo > a.start && lo+anonAroundPages*PageSize > p+PageSize {
			if _, backed := m.pages[lo-PageSize]; backed {
				break
			}
			lo -= PageSize
		}
		return lo, p + PageSize
	}
	return p, p + PageSize
}

// mapEntriesLocked maps e in one call where the nucleus can, else page by page.
func (m *Mem) mapEntriesLocked(e []MapEntry) error {
	if b, ok := m.nu.(BatchMapper); ok {
		return b.MapBatch(m.as, e)
	}
	for i, x := range e {
		if err := m.nu.Map(m.as, x.VA, x.PA, PageSize, Prot(x.Prot)); err != nil {
			for _, y := range e[:i] {
				m.nu.Unmap(m.as, y.VA, PageSize)
			}
			return err
		}
	}
	return nil
}

func (m *Mem) freeEntries(e []MapEntry) {
	for _, x := range e {
		m.nu.PageFree(x.PA)
	}
}

func containsPage(e []MapEntry, p uint64) bool {
	for _, x := range e {
		if x.VA == p {
			return true
		}
	}
	return false
}
