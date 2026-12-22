package ext2

// inodecache.go - the inodes read lately, decoded (BUG-0263): every walk
// read and decoded each directory's inode on its way again, a dozen for one
// name in a container's layer, as Linux's inode cache spares it. An inode
// is kept as the disk has it: putInode, the only writer of the fields kept
// here, forgets it, and one read while a write ran is not kept (gen). What
// get hands out is a copy, since callers change theirs before writing it.
// Extended attributes in the inode's extra space are not kept here.
// Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0263).

import "sync"

const maxCachedInodes = 8192 // about 2 MiB; past it some are dropped

type inodeCache struct {
	mu  sync.Mutex
	gen uint64 // counts forgets
	in  map[uint32]inode
}

// get is a copy of inode ino, or nil and the generation to put it with.
func (c *inodeCache) get(ino uint32) (*inode, uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if in, ok := c.in[ino]; ok {
		return &in, c.gen
	}
	return nil, c.gen
}

// put keeps in, read from the disk since gen, unless an inode was written
// meanwhile.
func (c *inodeCache) put(in *inode, gen uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.gen != gen {
		return
	}
	if c.in == nil {
		c.in = map[uint32]inode{}
	}
	for old := range c.in { // any one
		if len(c.in) < maxCachedInodes {
			break
		}
		delete(c.in, old)
	}
	c.in[in.ino] = *in
}

// forget drops inode ino, once it is written.
func (c *inodeCache) forget(ino uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen++
	delete(c.in, ino)
}
