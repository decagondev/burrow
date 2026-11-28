package proc

// cowaround.go - copy-on-write breaks in windows (W36-S03, BUG-0105): a
// write to a cow page beside a page this process already owns (one it
// broke, or never shared) breaks up to cowAroundPages cow pages at once,
// away from that neighbour as anonaround.go fills, under one lock of the
// family's frameRefs, with one Unmap of the run and one MapBatch. A forked
// child that rewrites its memory from one end, a pool's worker filling its
// heap, pays a fault per window, not per page. A lone write still breaks
// one page, so a child that writes a few pages before execve copies no
// more than it writes plus one window. Only plain private pages join a
// window (not the page cache's frames, which break alone, nor device or
// shared memory, which are never cow), and a page whose other owners are
// gone is made writable without a copy, as breakLocked does. Never copies
// a page while another owner can write it: copies happen under r.mu, as in
// breakLocked. Docs: docs/04-plan/waves/WAVE-36-bare-metal-speed.md.

// cowAroundPages is the window a sequential copy-on-write break takes.
const cowAroundPages = 16

// privateCow says whether pg is a plain private page still shared by fork.
func (pg page) privateCow() bool {
	return pg.cow && pg.cache == nil && pg.shm == nil && !pg.device && !pg.none // W38-S05: a none page stays unmapped
}

// ownedPlain says whether pg is a private page this process alone writes.
func (pg page) ownedPlain() bool {
	return !pg.cow && pg.cache == nil && pg.shm == nil && !pg.device
}

// breakAroundLocked breaks the cow page at p (m.mu held) and, when its
// neighbour says the writes are sequential, the cow pages of its window.
func (m *Mem) breakAroundLocked(p uint64, pg page) error {
	lo, hi := m.cowWindowLocked(p)
	if hi-lo == PageSize {
		_, err := m.breakLocked(p, pg)
		return err
	}
	r := m.refs
	entries := make([]MapEntry, 0, cowAroundPages)
	r.mu.Lock()
	for q := lo; q < hi; q += PageSize {
		old := m.pages[q]
		pa := old.pa
		if r.n[old.pa] >= 2 { // others own it: copy (none can write it while we hold r.mu)
			var err error
			if pa, err = m.nu.PageAlloc(); err != nil {
				if q <= p { // the faulting page itself, or one below it downward, has no frame
					r.mu.Unlock()
					m.undoCopiesLocked(entries)
					return err
				}
				break
			}
			copy(m.nu.Frame(pa), m.nu.Frame(old.pa))
		}
		entries = append(entries, MapEntry{VA: q, PA: pa, Prot: uint64(old.prot)})
	}
	for _, e := range entries { // the copies are made: the shares end
		if old := m.pages[e.VA]; e.PA != old.pa {
			if r.n[old.pa]--; r.n[old.pa] < 2 {
				delete(r.n, old.pa)
			}
		}
	}
	r.mu.Unlock()
	end := entries[len(entries)-1].VA + PageSize
	if err := m.nu.Unmap(m.as, entries[0].VA, end-entries[0].VA); err != nil {
		return err
	}
	if err := m.mapEntriesLocked(entries); err != nil {
		for _, e := range entries { // as breakLocked: the pages are gone, a fault fills them again
			m.nu.PageFree(e.PA) // a copy, or a frame whose other owners had gone
			delete(m.pages, e.VA)
		}
		return err
	}
	for _, e := range entries {
		m.pages[e.VA] = page{pa: e.PA, prot: m.pages[e.VA].prot}
	}
	return nil
}

// cowWindowLocked is the run of cow pages p's write breaks: p alone, or up
// to cowAroundPages from p away from a neighbour this process owns, each a
// plain private cow page it may write.
func (m *Mem) cowWindowLocked(p uint64) (lo, hi uint64) {
	joins := func(q uint64) bool {
		x, ok := m.pages[q]
		return ok && x.privateCow() && x.prot&ProtWrite != 0
	}
	if !joins(p) {
		return p, p + PageSize
	}
	below, okBelow := m.pages[p-PageSize]
	above, okAbove := m.pages[p+PageSize]
	switch {
	case okBelow && below.ownedPlain():
		hi = p + PageSize
		for hi < p+cowAroundPages*PageSize && hi < UserTop && joins(hi) {
			hi += PageSize
		}
		return p, hi
	case okAbove && above.ownedPlain():
		lo = p
		for lo+cowAroundPages*PageSize > p+PageSize && lo >= PageSize && joins(lo-PageSize) {
			lo -= PageSize
		}
		return lo, p + PageSize
	}
	return p, p + PageSize
}

// undoCopiesLocked frees the copies a window made before it failed; the
// shares they would have ended stay (r.mu was never dropped for them).
func (m *Mem) undoCopiesLocked(e []MapEntry) {
	for _, x := range e {
		if x.PA != m.pages[x.VA].pa {
			m.nu.PageFree(x.PA)
		}
	}
}
