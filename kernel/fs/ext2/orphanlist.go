package ext2

// orphanlist.go - the orphans of ext3 and ext4 (W57-S02): inodes Linux was
// about to free, or to shorten, when it was cut off, chained from the
// superblock through their deletion times, or, on newer volumes, listed in
// a file of their own too (orphan_file, S04). A writable mount finishes
// the work, as Linux does; one read only leaves it. Never follows a chain
// longer than the volume has inodes. Docs: ADR-0021.

import (
	"errors"
	"fmt"
)

const (
	sState      = 58
	sOrphanFile = 0x280 // its inode
	orphanMagic = 0x0B10CA04
	orphanTail  = 8      // the magic number and the sum, at each block's end
	stateErrors = 0x0002 // Linux found the volume damaged: e2fsck decides
)

// afterReplay finishes what a cut left once the journal is in place.
func (f *FS) afterReplay() error {
	if !f.Writable() {
		return nil
	}
	if f.Replayed.OnDisk {
		f.recount()
	}
	if err := f.freeOrphans(); err != nil {
		return err
	}
	return f.freeOrphanFile()
}

// recount makes the superblock's free counts the sum of the groups', as
// Linux does at each mount: while mounted it keeps them out of the journal.
func (f *FS) recount() {
	f.mu.Lock()
	defer f.mu.Unlock()
	var blocks, inodes uint32
	for g := range f.sb.groups {
		blocks += f.count(g, bgFreeBlocks)
		inodes += f.count(g, bgFreeInodes)
	}
	le.PutUint32(f.super[sFreeBlocks:], blocks)
	le.PutUint32(f.super[sFreeInodes:], inodes)
	f.pending = true // the next Sync writes them
}

// freeOrphans works off the list and writes the result.
func (f *FS) freeOrphans() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	next := le.Uint32(f.super[sLastOrphan:])
	if next == 0 {
		return nil
	}
	if le.Uint16(f.super[sState:])&stateErrors == 0 {
		for ; next != 0; f.Replayed.Orphans++ {
			if f.Replayed.Orphans > int(f.sb.inodes) {
				return errors.New("ext2: the list of orphans goes round")
			}
			if next < f.sb.firstIno {
				return fmt.Errorf("ext2: inode %d in the list of orphans", next)
			}
			kept, err := f.inode(next)
			if err != nil {
				return fmt.Errorf("ext2: orphans: %w", err)
			}
			in := *kept
			next = in.dtime
			in.dtime = 0
			if err := f.freeOrphan(&in); err != nil {
				return fmt.Errorf("ext2: orphan %d: %w", in.ino, err)
			}
		}
	}
	le.PutUint32(f.super[sLastOrphan:], 0)
	return f.commit()
}

// freeOrphanFile frees what the orphan file names, and empties it.
func (f *FS) freeOrphanFile() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sb.roCompat&roCompatOrphans == 0 {
		return nil
	}
	file, err := f.inode(le.Uint32(f.super[sOrphanFile:]))
	if err != nil || f.sb.compat&compatOrphanFile == 0 || !file.isReg() || file.size > int64(f.sb.blocks)*f.sb.blockSize {
		return fmt.Errorf("ext2: no orphan file where there should be one (%v)", err)
	}
	m, b := newBlockMap(f, file), make([]byte, f.sb.blockSize)
	list := b[:len(b)-orphanTail]
	for i := range uint64(file.size / f.sb.blockSize) {
		blk, err := m.lookup(i)
		if err == nil && blk == 0 {
			err = errors.New("a hole")
		}
		if err == nil {
			_, err = f.r.ReadAt(b, int64(blk)*f.sb.blockSize)
		}
		sum := func() uint32 { return crc32c(crc32c(file.seed, le.AppendUint64(nil, uint64(blk))), list) }
		tail := b[len(list):]
		if err == nil && (le.Uint32(tail) != orphanMagic || f.sb.hasCsum() && le.Uint32(tail[4:]) != sum()) {
			err = errChecksum
		}
		if err != nil {
			return fmt.Errorf("ext2: the orphan file's block %d: %w", i, err)
		}
		for off := 0; off < len(list); off += 4 {
			ino := le.Uint32(list[off:])
			if ino == 0 {
				continue
			}
			in, err := f.inode(ino)
			if err == nil && ino >= f.sb.firstIno {
				in.dtime = 0
				err = f.freeOrphan(in)
			}
			if err != nil {
				return fmt.Errorf("ext2: orphan %d: %w", ino, err)
			}
			f.Replayed.Orphans++
		}
		clear(list)
		if f.sb.hasCsum() {
			le.PutUint32(tail[4:], sum())
		}
		if err := f.putBlock(b, blk); err != nil {
			return err
		}
	}
	f.sb.roCompat &^= roCompatOrphans
	le.PutUint32(f.super[sFeatureROCompat:], f.sb.roCompat)
	return f.commit()
}

func (f *FS) freeOrphan(in *inode) error {
	if in.links == 0 {
		return f.release(in)
	}
	bs := f.sb.blockSize
	if f.hasBlocks(in) && in.isReg() { // shortened: its size is the new one already
		if err := f.trim(in, uint64((in.size+bs-1)/bs)); err != nil {
			return err
		}
	}
	return f.putInode(in, false)
}
