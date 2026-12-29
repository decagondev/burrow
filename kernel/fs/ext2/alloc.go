package ext2

// alloc.go - allocation (W19-S02): from the block and inode bitmaps of each
// group (groupwrite.go), the free counts in the group descriptors and the
// superblock kept in step with them. Blocks are
// taken from a goal onwards (the block after the last one a file got, so a
// file written in one go lies in a row); a directory's inode goes to the
// group with the most free inodes, a file's to its directory's group.
// Never hands out a block past the volume or a reserved inode, and never
// frees one twice: either is a corrupt volume, reported as an error.
// Docs: WAVE-19-unix.md.

import (
	"fmt"
	"syscall"
)

// gd is group g's descriptor, as stored.
func (f *FS) gd(g uint32) []byte { return f.gdt[int64(g)*f.sb.descSize : int64(g+1)*f.sb.descSize] }

func bit(b []byte, i uint32) bool { return b[i/8]&(1<<(i%8)) != 0 }

// groupBlocks is how many blocks group g has (the last may be short).
func (f *FS) groupBlocks(g uint32) uint32 {
	return min(f.sb.blocksPerGroup, f.sb.blocks-f.sb.firstDataBlock-g*f.sb.blocksPerGroup)
}

// allocBlock takes a free block, at goal or after it if it can.
func (f *FS) allocBlock(goal uint32) (uint32, error) {
	first, per := f.sb.firstDataBlock, f.sb.blocksPerGroup
	if goal < first || goal >= f.sb.blocks {
		goal = first
	}
	g0 := (goal - first) / per
	for k := uint32(0); k <= f.sb.groups; k++ { // the goal's group from the goal, the others, then the goal's group again
		g := (g0 + k) % f.sb.groups
		start := uint32(0)
		if k == 0 {
			start = (goal - first) % per
		}
		if f.count(g, bgFreeBlocks) == 0 {
			continue
		}
		bm, err := f.blockBitmap(g)
		if err != nil {
			return 0, err
		}
		for i := start; i < f.groupBlocks(g); i++ {
			if !bit(bm, i) && !f.held(first+g*per+i) {
				bm[i/8] |= 1 << (i % 8)
				f.blocksChanged(g)
				f.add(g, bgFreeBlocks, sFreeBlocks, -1)
				return first + g*per + i, nil
			}
		}
	}
	return 0, syscall.ENOSPC
}

func (f *FS) freeBlock(blk uint32) error {
	if blk < f.sb.firstDataBlock || blk >= f.sb.blocks {
		return fmt.Errorf("freeing block %d, past the volume", blk)
	}
	g, i := (blk-f.sb.firstDataBlock)/f.sb.blocksPerGroup, (blk-f.sb.firstDataBlock)%f.sb.blocksPerGroup
	bm, err := f.blockBitmap(g)
	if err != nil {
		return err
	}
	if !bit(bm, i) {
		return fmt.Errorf("block %d freed twice", blk)
	}
	bm[i/8] &^= 1 << (i % 8)
	if f.log != nil {
		f.log.free(blk)
	}
	f.blocksChanged(g)
	f.add(g, bgFreeBlocks, sFreeBlocks, 1)
	return nil
}

// allocInode takes a free inode for a directory (in the group with the
// most free inodes, which spreads directories out) or a file (near its
// directory, parent).
func (f *FS) allocInode(dir bool, parent uint32) (uint32, error) {
	g0 := (parent - 1) / f.sb.inodesPerGroup
	if dir {
		for g := range f.sb.groups {
			if f.count(g, bgFreeInodes) > f.count(g0, bgFreeInodes) {
				g0 = g
			}
		}
	}
	for k := range f.sb.groups {
		g := (g0 + k) % f.sb.groups
		if f.count(g, bgFreeInodes) == 0 {
			continue
		}
		bm, err := f.inodeBitmap(g)
		if err != nil {
			return 0, err
		}
		for i := range f.sb.inodesPerGroup {
			ino := g*f.sb.inodesPerGroup + i + 1
			if bit(bm, i) || ino < f.sb.firstIno || ino > f.sb.inodes {
				continue
			}
			if err := f.useInode(g, i); err != nil {
				return 0, err
			}
			bm[i/8] |= 1 << (i % 8)
			f.inodesChanged(g)
			f.add(g, bgFreeInodes, sFreeInodes, -1)
			if dir {
				f.add(g, bgUsedDirs, -1, 1)
			}
			return ino, nil
		}
	}
	return 0, syscall.ENOSPC
}

// useInode notes, before group g's inode i is taken, that its table is in
// use up to there: Linux and e2fsck never look at the rest, which mke2fs
// may have left unwritten. The block bitmap is set up with the inodes', as
// Linux does.
func (f *FS) useInode(g, i uint32) error {
	if !f.sb.groupSums() {
		return nil
	}
	if f.uninit(g, bgBlockUninit) {
		if _, err := f.blockBitmap(g); err != nil {
			return err
		}
		f.blocksChanged(g)
	}
	if per := f.sb.inodesPerGroup; i >= per-min(per, f.count(g, bgItableUnused)) {
		f.setCount(g, bgItableUnused, per-i-1)
	}
	return nil
}

func (f *FS) freeInode(ino uint32, dir bool) error {
	if dir {
		f.dropIndex(ino) // W45-S03: the number may name another directory next
	}
	g, i := (ino-1)/f.sb.inodesPerGroup, (ino-1)%f.sb.inodesPerGroup
	if ino < f.sb.firstIno || ino > f.sb.inodes {
		return fmt.Errorf("freeing inode %d, reserved or past the volume", ino)
	}
	bm, err := f.inodeBitmap(g)
	if err != nil {
		return err
	}
	if !bit(bm, i) {
		return fmt.Errorf("inode %d freed twice", ino)
	}
	bm[i/8] &^= 1 << (i % 8)
	f.inodesChanged(g)
	f.add(g, bgFreeInodes, sFreeInodes, 1)
	if dir {
		f.add(g, bgUsedDirs, -1, -1)
	}
	return nil
}
