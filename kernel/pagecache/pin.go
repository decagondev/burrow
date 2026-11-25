package pagecache

// pin.go - pages held for mappings (W33-S02): a process maps a cache page's
// frame itself instead of a copy, so every process that maps a library
// shares its frames. A pinned page is out of the LRU, so nothing evicts or
// reclaims it; dropped while pinned (its file changed), it leaves the
// index and its frame is freed at the last Unpin. Fork adds a holder with
// Ref. Never pins a page of an old generation: that mapping copies.

import (
	"errors"
	"io"
)

// ErrNoPage: the page could not be held (no memory to cache it in, or the
// file changed since it was opened); the caller copies instead.
var ErrNoPage = errors.New("pagecache: page not held")

// Pin holds the page of f at off (a multiple of PageBytes, inside size) in
// the cache for a mapping, reading it if it is missing, and gives its
// frame. Pass the frame to Unpin when the mapping lets it go.
func (c *Cache) Pin(f File, g Gen, src io.ReaderAt, size, off int64) (uint64, error) {
	if off%PageBytes != 0 || off < 0 {
		return 0, ErrNoPage
	}
	if off >= size {
		return 0, io.EOF
	}
	filled := false
	for {
		c.mu.Lock()
		if c.genLocked(f) != g {
			c.mu.Unlock()
			return 0, ErrNoPage
		}
		s := c.state(f)
		pg := s.pages[off/PageBytes]
		switch {
		case pg == nil && filled: // read past the cache, or dropped since: copy
			c.mu.Unlock()
			return 0, ErrNoPage
		case pg == nil:
			c.mu.Unlock()
			var one [1]byte
			if _, err := c.fill(f, g, src, size, one[:], off); err != nil {
				return 0, err
			}
			filled = true
		case !pg.ok:
			ready := pg.ready
			c.mu.Unlock()
			<-ready
		default:
			c.pinLocked(pg)
			c.mu.Unlock()
			return pg.pa, nil
		}
	}
}

func (c *Cache) pinLocked(pg *page) {
	if pg.pins == 0 {
		if pg.elem != nil {
			c.lru.Remove(pg.elem)
			pg.elem = nil
		}
		c.byPA[pg.pa] = pg
	}
	pg.pins++
}

// Ref adds a holder to the pinned frame pa (fork maps it in the child).
func (c *Cache) Ref(pa uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if pg := c.byPA[pa]; pg != nil {
		pg.pins++
	}
}

// Unpin lets go of one hold on frame pa; at the last, the page goes back
// to the LRU, or is freed if its file changed meanwhile.
func (c *Cache) Unpin(pa uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	pg := c.byPA[pa]
	if pg == nil {
		return
	}
	if pg.pins--; pg.pins > 0 {
		return
	}
	delete(c.byPA, pa)
	if pg.gone {
		c.fr.PageFree(pa)
		c.nPages--
		return
	}
	pg.elem = c.lru.PushFront(pg)
}

// PinnedBytes is how much of the cache mappings hold (meminfo's Mapped).
func (c *Cache) PinnedBytes() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return uint64(len(c.byPA)) * PageBytes
}
