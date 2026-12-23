package proc

// cachemap.go - file pages mapped from the page cache (W33-S02): a private
// mapping of a file whose file system reads through the page cache maps
// the cache's frame itself, read-only and marked cow, instead of a copy.
// The first write copies it (breakLocked), and the frame goes back to the
// cache with Unpin when the mapping lets it go (releaseLocked, Close); fork
// adds a holder (Ref). So every process that maps a library shares its
// frames, and starting a program costs mappings, not copies. A page the
// cache cannot hold (no memory for it, the file changed since it was
// opened, past the end of the file) is a copy, as before. Never writes a
// cache frame. Docs: docs/04-plan/waves/WAVE-33-file-cache.md.

import "burrow/kernel/pagecache"

// cachedPager is a file whose pages the page cache can hold for a mapping
// (ext2's and FAT's files).
type cachedPager interface {
	CachedPage(off int64) (*pagecache.Cache, uint64, error)
}

// mapCachedLocked maps page p of a's file from the page cache, if it can
// (m.mu held); false: map a copy instead.
func (m *Mem) mapCachedLocked(p uint64, a area) (page, bool) {
	cp, ok := a.file.(cachedPager)
	off := a.off + int64(p-a.start)
	if !ok || off%PageSize != 0 {
		return page{}, false
	}
	c, pa, err := cp.CachedPage(off)
	if err != nil {
		return page{}, false
	}
	pg := page{pa: pa, prot: a.prot, cow: true, cache: c}
	if err := m.nu.Map(m.as, p, pa, PageSize, pg.hwProt()); err != nil {
		c.Unpin(pa)
		return page{}, false
	}
	m.pages[p] = pg
	return pg, true
}

// mapCachedAroundLocked maps p and the other pages of its fault-around
// window that are not backed yet from the page cache (m.mu held); false
// if p itself could not be.
func (m *Mem) mapCachedAroundLocked(p, lo, hi uint64, a area) (page, bool) {
	var got page
	ok := false
	for q := lo; q < hi; q += PageSize {
		if _, backed := m.pages[q]; backed && q != p {
			continue
		}
		pg, mapped := m.mapCachedLocked(q, a)
		if q == p {
			got, ok = pg, mapped
		}
	}
	return got, ok
}

// copyCachedLocked makes the cache page at va this process's own for a
// write (m.mu held): always a copy, as the frame is the cache's.
func (m *Mem) copyCachedLocked(va uint64, pg page) (page, error) {
	pa, err := m.nu.PageAlloc()
	if err != nil {
		return pg, err
	}
	copy(m.nu.Frame(pa), m.nu.Frame(pg.pa))
	if err := m.nu.Unmap(m.as, va, PageSize); err != nil {
		m.nu.PageFree(pa)
		return pg, err
	}
	own := page{pa: pa, prot: pg.prot}
	if err := m.nu.Map(m.as, va, pa, PageSize, own.prot); err != nil {
		m.nu.PageFree(pa)
		delete(m.pages, va)
		pg.cache.Unpin(pg.pa)
		return pg, err
	}
	m.pages[va] = own
	pg.cache.Unpin(pg.pa)
	return own, nil
}

// presentPager is a file that can also say which of its pages from off on
// the page cache has already (ext2's and FAT's files): it pins those, puts
// their frames in pas and 0 for the others, and reads nothing. wait false:
// the caller may not wait either, and nil is a fine answer.
type presentPager interface {
	CachedRun(off int64, pas []uint64, wait bool) *pagecache.Cache
}

// mapPresentLocked maps the pages of p's fault-around window that the page
// cache has already and that are not backed yet, in one call (BUG-0275:
// rustc touches thousands of pages of its 300 MB library at every start, a
// fault each; Linux maps the cached ones around a fault, too). Nothing is
// read for it, so a program that looks at a little of many files pays for
// no more than before. It says whether p itself is mapped now (m.mu held).
func (m *Mem) mapPresentLocked(p uint64, a area, wait bool) bool {
	pp, ok := a.file.(presentPager)
	if !ok || a.off%PageSize != 0 {
		return false
	}
	lo := max(a.start, p&^(faultAround-1))
	hi := min(a.end, p&^(faultAround-1)+faultAround)
	var frames [faultAround / PageSize]uint64
	pas := frames[:(hi-lo)/PageSize]
	c := pp.CachedRun(a.off+int64(lo-a.start), pas, wait)
	if c == nil {
		return false
	}
	var room [faultAround / PageSize]MapEntry
	entries := room[:0]
	pg := page{prot: a.prot, cow: true, cache: c}
	for i, pa := range pas {
		va := lo + uint64(i)*PageSize
		if pa == 0 {
			continue
		}
		if _, backed := m.pages[va]; backed {
			c.Unpin(pa)
			continue
		}
		entries = append(entries, MapEntry{VA: va, PA: pa, Prot: uint64(pg.hwProt())})
	}
	if len(entries) > 0 && m.mapEntriesLocked(entries) != nil {
		for _, e := range entries {
			c.Unpin(e.PA)
		}
		return false
	}
	for _, e := range entries {
		pg.pa = e.PA
		m.pages[e.VA] = pg
	}
	_, backed := m.pages[p]
	return backed
}
