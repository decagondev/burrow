package ext2

// orphanlist.go - the list of orphans of ext3 and ext4 (W57-S02): inodes
// Linux was about to free, or to shorten, when it was cut off, chained from
// the superblock through their deletion times. A writable mount finishes
// the work, as Linux does; one read only leaves it. Never follows a chain
// longer than the volume has inodes. Docs: ADR-0021.

import (
	"errors"
	"fmt"
)

const (
	sState      = 58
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
	return f.freeOrphans()
}

// recount makes the superblock's free counts the sum of the groups', as
// Linux does at each mount: while mounted it keeps them out of the journal.
func (f *FS) recount() {
	f.mu.Lock()
	defer f.mu.Unlock()
	var blocks, inodes uint32
	for g := range f.sb.groups {
		blocks += uint32(le.Uint16(f.gd(g)[bgFreeBlocks:]))
		inodes += uint32(le.Uint16(f.gd(g)[bgFreeInodes:]))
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
