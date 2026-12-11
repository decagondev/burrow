package block

// cachewb.go - the write-back half of Cache (W47-S02, E46.F02): a small
// write lands in the cache's chunks (a chunk it covers only in part is read
// first) and marks them dirty; Flush, or more than maxDirty dirty chunks,
// writes them in disk order, neighbours merged into one command of up to
// wbRunChunks. Dirty chunks are never evicted, and a big read that skips
// the cache is overlaid with them. A failed write leaves its chunks dirty
// for the next try. ext2's metadata (inodes, directories, bitmaps) thus
// reaches the disk at its Sync, not at every operation. Never writes a
// chunk the cache has not read or been given whole. Docs:
// docs/04-plan/waves/WAVE-47-ext2-speed.md.

import "sort"

// wbRunChunks bounds one write of merged dirty chunks (256 KiB).
const wbRunChunks = 64

// NewWriteBackCache caches up to sizeBytes of w's small reads and keeps
// its small writes until Flush, writing them early once more than
// maxDirtyBytes wait.
func NewWriteBackCache(w Writer, sizeBytes, maxDirtyBytes int) *Cache {
	c := NewCache(w, sizeBytes)
	c.writeBack, c.dirty = true, map[uint64]bool{}
	c.maxDirty = max(1, maxDirtyBytes/CacheChunkBytes)
	return c
}

// Dirty is how many bytes wait for Flush.
func (c *Cache) Dirty() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.dirty) * int(c.perChunk) * c.d.SectorSize()
}

// writeSmall puts buf into the chunks it overlaps and marks them dirty.
// c.mu is held.
func (c *Cache) writeSmall(lba uint64, buf []byte) error {
	if err := CheckRange(c, lba, buf); err != nil || len(buf) == 0 {
		return err
	}
	ss := uint64(c.d.SectorSize())
	end := lba + uint64(len(buf))/ss
	for i := lba / c.perChunk; i <= (end-1)/c.perChunk; i++ {
		e, ok := c.chunks[i]
		if !ok {
			start, stop := i*c.perChunk, min((i+1)*c.perChunk, c.d.Sectors())
			if lba <= start && end >= stop { // the write covers it: nothing to read
				ch := &chunk{index: i, data: make([]byte, (stop-start)*ss)}
				e = c.lru.PushFront(ch)
				c.chunks[i] = e
			} else if _, err := c.fill(i, i+1); err != nil {
				return err
			} else {
				e = c.chunks[i]
			}
		}
		c.lru.MoveToFront(e)
		copyChunk(e.Value.(*chunk).data, i*c.perChunk*ss, buf, lba*ss)
		c.dirty[i] = true
	}
	c.trim()
	if len(c.dirty) > c.maxDirty {
		return c.writeDirty()
	}
	return nil
}

// writeDirty writes every dirty chunk in disk order, merging neighbours.
// c.mu is held.
func (c *Cache) writeDirty() error {
	if len(c.dirty) == 0 {
		return nil
	}
	idx := make([]uint64, 0, len(c.dirty))
	for i := range c.dirty {
		idx = append(idx, i)
	}
	sort.Slice(idx, func(a, b int) bool { return idx[a] < idx[b] })
	for len(idx) > 0 {
		n := 1
		for n < len(idx) && n < wbRunChunks && idx[n] == idx[n-1]+1 {
			n++
		}
		var buf []byte
		for _, i := range idx[:n] {
			buf = append(buf, c.chunks[i].Value.(*chunk).data...)
		}
		if err := c.w.WriteSectors(idx[0]*c.perChunk, buf); err != nil {
			return err // these and the rest stay dirty
		}
		c.flushed++
		for _, i := range idx[:n] {
			delete(c.dirty, i)
		}
		idx = idx[n:]
	}
	c.trim()
	return nil
}

// readBig reads buf at lba from the disk, past the cache, without holding
// c.mu. In write-back mode the chunks still dirty are copied over it; if a
// flush wrote some meanwhile (BUG-0198), they are no longer dirty but the
// disk read may have come before their write, so it is read again under
// c.mu, where no flush can run.
func (c *Cache) readBig(lba uint64, buf []byte) error {
	if !c.writeBack {
		return c.d.ReadSectors(lba, buf)
	}
	c.mu.Lock()
	seen := c.flushed
	c.mu.Unlock()
	if err := c.d.ReadSectors(lba, buf); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.flushed != seen {
		if err := c.d.ReadSectors(lba, buf); err != nil {
			return err
		}
	}
	c.overlay(lba, buf) // chunks the disk does not have yet
	return nil
}

// overlay copies the cached chunks a disk read of buf at lba overlaps into
// it: in write-back mode they may be newer. c.mu is held.
func (c *Cache) overlay(lba uint64, buf []byte) {
	ss := uint64(c.d.SectorSize())
	end := lba + uint64(len(buf))/ss
	for i := lba / c.perChunk; i <= (end-1)/c.perChunk; i++ {
		if c.dirty[i] {
			copyChunk(buf, lba*ss, c.chunks[i].Value.(*chunk).data, i*c.perChunk*ss)
		}
	}
}
