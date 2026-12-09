package ext2

// orphan.go - a file removed while it is open in place lives on until its
// last close, as on Linux (W45-S04; opened for reading too since W46-S04,
// BUG-0191: its inode number and blocks went to the next file made, and
// the reader read that file): unlink and a replacing rename take its
// name and leave the inode with no links, its blocks still its own, while
// any block file holds it; the last Close frees its data and the inode.
// Before, the kernel read such a file whole into its own memory first
// (proc's detachLocked), and OpenJDK's LargeMapTest, which removes a 4 GiB
// sparse file it has open, ran the Go kernel out of frames. An orphan left
// by a crash keeps its blocks until e2fsck frees it (no orphan list).
// Docs: docs/04-plan/waves/WAVE-45-java.md (S04).

import "sync"

// holds counts the block files open on each inode.
type holds struct {
	mu sync.Mutex
	n  map[uint32]int
}

func (h *holds) add(ino uint32) {
	h.mu.Lock()
	if h.n == nil {
		h.n = map[uint32]int{}
	}
	h.n[ino]++
	h.mu.Unlock()
}

// drop says whether that was the last hold.
func (h *holds) drop(ino uint32) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.n[ino]--; h.n[ino] > 0 {
		return false
	}
	delete(h.n, ino)
	return true
}

func (h *holds) held(ino uint32) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.n[ino] > 0
}

// Close lets the file go; the last close of a removed file frees it.
// A block file is not used after Close.
func (b *blockFile) Close() error { return b.f.letGo(b.ino, b.name) }

// letGo drops one hold on ino (a block file's or, since BUG-0191, a read
// handle's); the last one of a removed file frees it.
func (f *FS) letGo(ino uint32, name string) error {
	if !f.holds.drop(ino) || !f.Writable() {
		return nil
	}
	f.mu.RLock() // most files are still named: no write lock for them
	in, err := f.inode(ino)
	gone := err == nil && in.isReg() && in.links == 0 && in.dtime == 0
	f.mu.RUnlock()
	if !gone {
		return nil
	}
	return f.change("free", name, func() error {
		if f.holds.held(ino) {
			return nil
		}
		in, err := f.inode(ino)
		if err != nil || !in.isReg() || in.links > 0 || in.dtime != 0 {
			return err // still named, or already gone
		}
		return f.release(in)
	})
}

// release frees a nameless inode: its attribute block, data and number.
func (f *FS) release(in *inode) error {
	if err := f.releaseXattrBlock(in); err != nil { // W41-S02
		return err
	}
	if err := f.freeData(in); err != nil {
		return err
	}
	in.dtime, in.size = f.stamp().s, 0
	if err := f.putInode(in, false); err != nil {
		return err
	}
	return f.freeInode(in.ino, in.isDir())
}
