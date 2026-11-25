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
