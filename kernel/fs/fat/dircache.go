// dircache.go - decoded directories kept between lookups (BUG-0085). Every
// path walk decodes each directory it passes, and a lookup in a directory of
// 2059 files (Node's test/parallel) read about 400 clusters from the disk
// each time: Node's loader stats dozens of paths per program, so a trivial
// test took 36 s on Burrow. The cache holds what readDir returns, keyed by
// the directory's first cluster. It must never outlive a change: every
// writer takes the volume's lock through lockWrite and lets it go through
// unlockWrite, which both empty it (a writer's own path walk may fill it
// with a directory it is about to change), and writers themselves always
// scan the disk afresh (they need slot offsets).
// See docs/living/BUGS_AND_MITIGATIONS.md (BUG-0085).
package fat

import "sync"

// dirCacheMax bounds the cache by directories; past it the cache is emptied
// and refills with what is in use.
const dirCacheMax = 256

type dirCache struct {
	mu   sync.Mutex
	ents map[uint32][]*entry
}

func (c *dirCache) get(first uint32) ([]*entry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.ents[first]
	return e, ok
}

func (c *dirCache) put(first uint32, ents []*entry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ents == nil || len(c.ents) >= dirCacheMax {
		c.ents = map[uint32][]*entry{}
	}
	c.ents[first] = ents
}

func (c *dirCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ents = nil
}

// lockWrite takes the volume's lock for a change and drops every cached
// directory, so no reader sees one from before the change.
func (f *FS) lockWrite() {
	f.mu.Lock()
	f.dirs.clear()
	f.invalidatePages()
}

// unlockWrite ends a change: whatever the writer's own lookups cached may
// be stale now, so the cache is emptied again before readers come back.
func (f *FS) unlockWrite() {
	f.dirs.clear()
	f.invalidatePages()
	f.mu.Unlock()
}

// invalidatePages starts a new generation of every file in the page cache
// (W33-S01): FAT files have no number that survives a change, so any write
// drops the volume's pages, as for its directories.
func (f *FS) invalidatePages() {
	if f.cache != nil {
		f.cache.InvalidateVolume(f.vol)
	}
}
