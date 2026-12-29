package ext2

// dirtail.go - the sum of a directory's block (W57-S03): on a volume with
// metadata_csum each block of entries ends in one of 12 bytes that names
// nothing and holds the sum. The code that changes directories sees blocks
// without it (dirEntries) and hands them to putDirBlock, which puts it
// back. The blocks of an index on disk have none, so when a change drops
// the index they get one: Linux reads them as plain blocks from then on.
// Never lets an entry reach into the tail. Docs: ADR-0021.

import "fmt"

// dirRoom is how many bytes of a directory's block hold entries.
func (s *super) dirRoom() int {
	if s.hasCsum() {
		return int(s.blockSize) - dirTailSize
	}
	return int(s.blockSize)
}

// dirEntries is block b without its tail; an index's block, which has none,
// is made to end before it, taking the room from its last entry.
func (s *super) dirEntries(b []byte, tail bool) ([]byte, error) {
	room := s.dirRoom()
	if room == len(b) || tail {
		return b[:room], nil
	}
	for off := 0; off+deName <= len(b); {
		rec := int(le.Uint16(b[off+deRecLen:]))
		if rec < deName || off+rec > len(b) {
			return nil, errBrokenEntry
		}
		if off+rec == len(b) {
			used := deName
			if le.Uint32(b[off+deInode:]) != 0 {
				used = recLen(int(b[off+deNameLen]))
			}
			if off+used > room {
				break
			}
			le.PutUint16(b[off+deRecLen:], uint16(room-off))
			return b[:room], nil
		}
		off += rec
	}
	return nil, fmt.Errorf("a directory block with no room for its checksum")
}

// putDirBlock writes dir's block, whose entries are b, to blk.
func (f *FS) putDirBlock(dir *inode, b []byte, blk uint32) error {
	room := f.sb.dirRoom()
	b = b[:f.sb.blockSize]
	if t := b[room:]; len(t) > 0 {
		clear(t)
		le.PutUint16(t[deRecLen:], dirTailSize)
		t[deFileType] = dirTailType
		le.PutUint32(t[dirTailCsum:], crc32c(dir.seed, b[:room]))
	}
	return f.putBlock(b, blk)
}

// dropHtree makes dir a plain list: its index is not kept up to date.
func (f *FS) dropHtree(dir *inode) error {
	if dir.flags&indexFlag == 0 {
		return nil
	}
	if !f.sb.hasCsum() {
		dir.flags &^= indexFlag // the index's blocks read as empty ones
		return nil
	}
	raw := make([]byte, f.sb.blockSize)
	m := newBlockMap(f, dir)
	for i := range uint64(dir.size / f.sb.blockSize) {
		blk, err := m.lookup(i)
		if err != nil || blk == 0 {
			return fmt.Errorf("inode %d: directory block %d missing (%v)", dir.ino, i, err)
		}
		if _, err := f.r.ReadAt(raw, int64(blk)*f.sb.blockSize); err != nil {
			return err
		}
		if dirTailOf(dir, int64(i), raw) {
			continue
		}
		b, err := f.sb.dirEntries(raw, false)
		if err != nil {
			return fmt.Errorf("inode %d: %w", dir.ino, err)
		}
		if err := f.putDirBlock(dir, b, blk); err != nil {
			return err
		}
	}
	dir.flags &^= indexFlag
	return nil
}
