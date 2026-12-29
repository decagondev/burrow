package ext2

// groups.go - the block groups' descriptors (W57-S01): 32 bytes each, or
// more on a 64-bit volume, whose second half holds the upper bits; in a row
// after the superblock, or with meta_bg spread over the groups they
// describe. A volume never reaches 2^32 blocks here (parseSuper), so the
// upper bits of a block's number must be zero. Never trusts a table's place
// without checking it lies on the volume. Docs: ADR-0021.

import "fmt"

const (
	sFirstMetaBG    = 260
	sBackupGroups   = 0x24C // the two groups with a copy, under sparse_super2
	sDescSize       = 254
	oldDescSize     = 32
	minDescSize64   = 64
	bgInodeTableHi  = 40
	maxDescTableMiB = 64 // 1 M groups of 64 bytes: 128 TiB of 4 KiB blocks
)

// readDescs reads every group's descriptor and checks it, and returns the
// byte offset of each group's inode table too.
func (s *super) readDescs(read func(b []byte, off int64) error) (gdt []byte, tables []int64, err error) {
	size := int64(s.groups) * s.descSize
	if size > maxDescTableMiB<<20 {
		return nil, nil, fmt.Errorf("ext2: implausible geometry: %d groups", s.groups)
	}
	gdt = make([]byte, size)
	first := int64(s.firstDataBlock) + 1
	inRow := size
	if s.incompat&incompatMetaBG != 0 {
		inRow = min(size, int64(s.firstMetaBG)*s.blockSize)
	}
	if err := read(gdt[:inRow], first*s.blockSize); err != nil {
		return nil, nil, fmt.Errorf("ext2: group descriptors: %w", err)
	}
	for off := inRow; off < size; off += s.blockSize {
		i := off / s.blockSize
		if err := read(gdt[off:min(off+s.blockSize, size)], s.descBlock(i)*s.blockSize); err != nil {
			return nil, nil, fmt.Errorf("ext2: block %d of the group descriptors: %w", i, err)
		}
	}
	itable := (int64(s.inodesPerGroup)*s.inodeSize + s.blockSize - 1) / s.blockSize
	for g := range s.groups {
		d := gdt[int64(g)*s.descSize : int64(g+1)*s.descSize]
		if err := s.checkDesc(g, d); err != nil {
			return nil, nil, err
		}
		blk := int64(le.Uint32(d[bgInodeTable:]))
		if s.descSize >= minDescSize64 {
			blk |= int64(le.Uint32(d[bgInodeTableHi:])) << 32
		}
		if blk <= 0 || blk+itable > int64(s.blocks) {
			return nil, nil, fmt.Errorf("ext2: group %d: inode table at block %d", g, blk)
		}
		tables = append(tables, blk*s.blockSize)
	}
	return gdt, tables, nil
}

// descBlock is the disk block with block i of the descriptors: in a row
// after the superblock, or with meta_bg in the first group it describes.
func (s *super) descBlock(i int64) int64 {
	if s.incompat&incompatMetaBG == 0 || i < int64(s.firstMetaBG) {
		return int64(s.firstDataBlock) + 1 + i
	}
	g := i * (s.blockSize / s.descSize)
	blk := int64(s.firstDataBlock) + g*int64(s.blocksPerGroup)
	if s.hasSuper(uint32(g)) {
		blk++
	}
	return blk
}

// hasSuper says whether group g starts with a copy of the superblock.
func (s *super) hasSuper(g uint32) bool {
	switch {
	case g == 0:
		return true
	case s.compat&compatSparseSuper2 != 0:
		return g == s.backupGroups[0] || g == s.backupGroups[1]
	case s.roCompat&roCompatSparseSuper == 0 || g == 1:
		return true
	}
	for _, p := range []uint32{3, 5, 7} {
		n := uint64(p)
		for n < uint64(g) {
			n *= uint64(p)
		}
		if n == uint64(g) {
			return true
		}
	}
	return false
}
