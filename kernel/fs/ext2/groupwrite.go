package ext2

// groupwrite.go - the groups' bitmaps and descriptors, kept while a volume
// is written (W57-S03): a bitmap read once and checked by the sum in its
// descriptor, or, for a group mke2fs never set up, made from what the group
// must hold; the counts, in 16 bits or 32; and at commit the changed
// bitmaps, their sums, the descriptors with theirs, each to its block.
// Copies of the descriptors in other groups stay as mke2fs wrote them, as
// Linux leaves them. Never uses a bitmap whose sum does not match: the next
// block it gave out might be somebody's. Docs: ADR-0021; Linux's
// fs/ext4/balloc.c, ialloc.c.

import (
	"fmt"
	"math/bits"
)

const (
	bgFlags           = 18
	bgInodeUninit     = 0x1 // the inode bitmap was never written: all free
	bgBlockUninit     = 0x2 // nor the block bitmap: only the group's own tables are in use
	bgBlockBitmapCsum = 24
	bgInodeBitmapCsum = 26
	bgItableUnused    = 28 // inodes at the table's end never used
	bgCsumHi          = 32 // from a sum's lower half to its upper one
	bgBlockBitmapHi   = 32
	bgInodeBitmapHi   = 36
	sReservedGDT      = 206
)

// countHi is where the upper half of each count is, on a 64-bit volume.
var countHi = map[int]int{bgFreeBlocks: 44, bgFreeInodes: 46, bgUsedDirs: 48, bgItableUnused: 50}

// groupSums says whether descriptors have sums, and flags that mean something.
func (s *super) groupSums() bool {
	return s.roCompat&(roCompatMetadataCsum|roCompatGDTCsum) != 0
}

// count is one of group g's counts.
func (f *FS) count(g uint32, off int) uint32 {
	d := f.gd(g)
	n := uint32(le.Uint16(d[off:]))
	if f.sb.descSize >= minDescSize64 {
		n |= uint32(le.Uint16(d[countHi[off]:])) << 16
	}
	return n
}

func (f *FS) setCount(g uint32, off int, n uint32) {
	d := f.gd(g)
	le.PutUint16(d[off:], uint16(n))
	if f.sb.descSize >= minDescSize64 {
		le.PutUint16(d[countHi[off]:], uint16(n>>16))
	}
	f.touched[g] = true
}

// add changes a count of group g and the superblock's beside it.
func (f *FS) add(g uint32, gdOff, sbOff int, delta int) {
	f.setCount(g, gdOff, uint32(int(f.count(g, gdOff))+delta))
	if sbOff >= 0 {
		le.PutUint32(f.super[sbOff:], uint32(int(le.Uint32(f.super[sbOff:]))+delta))
	}
}

// uninit says whether group g has flag.
func (f *FS) uninit(g uint32, flag uint16) bool {
	return f.sb.groupSums() && le.Uint16(f.gd(g)[bgFlags:])&flag != 0
}

func (f *FS) setUp(g uint32, flag uint16) {
	d := f.gd(g)
	le.PutUint16(d[bgFlags:], le.Uint16(d[bgFlags:])&^flag)
}

// blockBitmap and inodeBitmap are group g's; blocksChanged and
// inodesChanged say that their holder changed them.
func (f *FS) blockBitmap(g uint32) ([]byte, error) {
	return f.bitmap(g, bgBlockBitmap, bgBlockBitmapHi, bgBlockBitmapCsum, f.sb.blocksPerGroup, func() ([]byte, error) {
		if !f.uninit(g, bgBlockUninit) {
			return nil, nil
		}
		return f.firstBlockBitmap(g)
	})
}

func (f *FS) inodeBitmap(g uint32) ([]byte, error) {
	return f.bitmap(g, bgInodeBitmap, bgInodeBitmapHi, bgInodeBitmapCsum, f.sb.inodesPerGroup, func() ([]byte, error) {
		if !f.uninit(g, bgInodeUninit) {
			return nil, nil
		}
		b := make([]byte, f.sb.blockSize)
		setBits(b, f.sb.inodesPerGroup, uint32(len(b)*8))
		return b, nil
	})
}

func (f *FS) blocksChanged(g uint32) {
	f.setUp(g, bgBlockUninit)
	f.dirty[le.Uint32(f.gd(g)[bgBlockBitmap:])] = true
	f.touched[g] = true
}

func (f *FS) inodesChanged(g uint32) {
	f.setUp(g, bgInodeUninit)
	f.dirty[le.Uint32(f.gd(g)[bgInodeBitmap:])] = true
	f.touched[g] = true
}

// bitmap is the bitmap whose block g's descriptor has at off: kept, or made
// by first, or read and checked against the sum at sumOff, which covers
// its first n bits.
func (f *FS) bitmap(g uint32, off, hi, sumOff int, n uint32, first func() ([]byte, error)) ([]byte, error) {
	d := f.gd(g)
	blk := le.Uint32(d[off:])
	if b, ok := f.bitmaps[blk]; ok {
		return b, nil
	}
	if blk == 0 || blk >= f.sb.blocks || f.sb.descSize >= minDescSize64 && le.Uint32(d[hi:]) != 0 {
		return nil, fmt.Errorf("a bitmap at block %d", blk)
	}
	b, err := first()
	if err != nil {
		return nil, err
	}
	if b == nil {
		b = make([]byte, f.sb.blockSize)
		if _, err := f.r.ReadAt(b, int64(blk)*f.sb.blockSize); err != nil {
			return nil, err
		}
		if sum, mask := f.bitmapSum(b, n); f.sb.hasCsum() && sum&mask != f.storedSum(g, sumOff) {
			return nil, fmt.Errorf("group %d: a bitmap with %w", g, errChecksum)
		}
	}
	f.bitmaps[blk] = b
	return b, nil
}

// bitmapSum is the sum of b's first n bits, and which of its bits are kept.
func (f *FS) bitmapSum(b []byte, n uint32) (sum, mask uint32) {
	if f.sb.descSize < minDescSize64 {
		return crc32c(f.sb.seed, b[:n/8]), 0xFFFF
	}
	return crc32c(f.sb.seed, b[:n/8]), ^uint32(0)
}

func (f *FS) storedSum(g uint32, off int) uint32 {
	d := f.gd(g)
	sum := uint32(le.Uint16(d[off:]))
	if f.sb.descSize >= minDescSize64 {
		sum |= uint32(le.Uint16(d[off+bgCsumHi:])) << 16
	}
	return sum
}

func (f *FS) storeSum(g uint32, off int, sum uint32) {
	d := f.gd(g)
	le.PutUint16(d[off:], uint16(sum))
	if f.sb.descSize >= minDescSize64 {
		le.PutUint16(d[off+bgCsumHi:], uint16(sum>>16))
	}
}

func setBits(b []byte, from, to uint32) {
	for i := from; i < to; i++ {
		b[i/8] |= 1 << (i % 8)
	}
}

// firstBlockBitmap is the block bitmap of a group never used: the
// superblock's and descriptors' copies, every bitmap and inode table that
// lies in it, and what is past its end.
func (f *FS) firstBlockBitmap(g uint32) ([]byte, error) {
	s := &f.sb
	b := make([]byte, s.blockSize)
	start, size := s.firstDataBlock+g*s.blocksPerGroup, f.groupBlocks(g)
	mark := func(blk, n uint32) {
		from, to := max(blk, start), min(uint64(blk)+uint64(n), uint64(start)+uint64(size))
		if uint64(from) < to {
			setBits(b, from-start, uint32(to-uint64(start)))
		}
	}
	mark(start, s.headBlocks(g, uint32(le.Uint16(f.super[sReservedGDT:]))))
	table := uint32((int64(s.inodesPerGroup)*s.inodeSize + s.blockSize - 1) / s.blockSize)
	for o := range s.groups { // with flex_bg any group's
		d := f.gd(o)
		mark(le.Uint32(d[bgBlockBitmap:]), 1)
		mark(le.Uint32(d[bgInodeBitmap:]), 1)
		mark(le.Uint32(d[bgInodeTable:]), table)
	}
	setBits(b, size, uint32(len(b)*8))
	used := 0
	for _, x := range b {
		used += bits.OnesCount8(x)
	}
	if free := uint32(len(b)*8 - used); free != f.count(g, bgFreeBlocks) {
		return nil, fmt.Errorf("group %d, never used: %d blocks free, its descriptor says %d", g, free, f.count(g, bgFreeBlocks))
	}
	return b, nil
}

// headBlocks is how many blocks group g starts with that hold copies of
// the superblock and the descriptors, reserved ones among them.
func (s *super) headBlocks(g, reserved uint32) uint32 {
	n := uint32(0)
	if s.hasSuper(g) {
		n = 1
	}
	perBlock := uint32(s.blockSize / s.descSize)
	if meta := g / perBlock; s.incompat&incompatMetaBG != 0 && meta >= s.firstMetaBG {
		if i := g % perBlock; i == 0 || i == 1 || i == perBlock-1 {
			n++
		}
		return n
	}
	if n == 0 {
		return 0
	}
	table := (s.groups + perBlock - 1) / perBlock
	if s.incompat&incompatMetaBG != 0 {
		table = min(table, s.firstMetaBG)
	}
	return n + table + reserved
}

// writeGroups writes the changed bitmaps and descriptors.
func (f *FS) writeGroups() error {
	blocks := map[int64]bool{} // of the descriptors' table
	for g := range f.touched {
		d := f.gd(g)
		if f.sb.hasCsum() {
			if b := f.bitmaps[le.Uint32(d[bgBlockBitmap:])]; b != nil && !f.uninit(g, bgBlockUninit) {
				sum, _ := f.bitmapSum(b, f.sb.blocksPerGroup)
				f.storeSum(g, bgBlockBitmapCsum, sum)
			}
			if b := f.bitmaps[le.Uint32(d[bgInodeBitmap:])]; b != nil && !f.uninit(g, bgInodeUninit) {
				sum, _ := f.bitmapSum(b, f.sb.inodesPerGroup)
				f.storeSum(g, bgInodeBitmapCsum, sum)
			}
		}
		if f.sb.groupSums() {
			le.PutUint16(d[bgChecksum:], f.sb.descCsum(g, d))
		}
		blocks[int64(g)*f.sb.descSize/f.sb.blockSize] = true
	}
	for blk := range f.dirty {
		if err := f.putBlock(f.bitmaps[blk], blk); err != nil {
			return err
		}
		delete(f.dirty, blk)
	}
	for i := range blocks {
		from := i * f.sb.blockSize
		part := f.gdt[from:min(from+f.sb.blockSize, int64(len(f.gdt)))]
		if _, err := f.disk.WriteAt(part, f.sb.descBlock(i)*f.sb.blockSize); err != nil {
			return err
		}
	}
	clear(f.touched)
	return nil
}
